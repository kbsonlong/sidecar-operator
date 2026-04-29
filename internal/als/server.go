package als

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	accesslogdatav3 "github.com/envoyproxy/go-control-plane/envoy/data/accesslog/v3"
	accesslogv3 "github.com/envoyproxy/go-control-plane/envoy/service/accesslog/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sidecar-operator/internal/metrics"
	"sidecar-operator/internal/policy"
	"sidecar-operator/internal/store"
)

type SidecarPatcher interface {
	EnsureHostAllowed(ctx context.Context, sourceNamespace, sourceWorkload, host string) (bool, error)
}

type ServerConfig struct {
	Logger      *slog.Logger
	Policy      *policy.Policy
	Patcher     SidecarPatcher
	Store       store.Store
	Metrics     *metrics.Metrics
	AutoPatch   bool
	AllowSuffix string
}

type Server struct {
	accesslogv3.UnimplementedAccessLogServiceServer

	logger      *slog.Logger
	policy      *policy.Policy
	patcher     SidecarPatcher
	store       store.Store
	metrics     *metrics.Metrics
	autoPatch   bool
	allowSuffix string
}

func NewServer(cfg ServerConfig) *Server {
	l := cfg.Logger
	if l == nil {
		l = slog.Default()
	}
	return &Server{
		logger:      l,
		policy:      cfg.Policy,
		patcher:     cfg.Patcher,
		store:       cfg.Store,
		metrics:     cfg.Metrics,
		autoPatch:   cfg.AutoPatch,
		allowSuffix: cfg.AllowSuffix,
	}
}

func (s *Server) StreamAccessLogs(stream accesslogv3.AccessLogService_StreamAccessLogsServer) error {
	ctx := stream.Context()
	for {
		msg, err := stream.Recv()
		if err != nil {
			return err
		}

		if msg.GetHttpLogs() != nil {
			for _, e := range msg.GetHttpLogs().GetLogEntry() {
				if err := s.handleHTTPEntry(ctx, e); err != nil {
					s.logger.Warn("handle http log entry failed", "err", err)
				}
			}
		}
		if msg.GetTcpLogs() != nil {
			for _, e := range msg.GetTcpLogs().GetLogEntry() {
				if err := s.handleTCPEntry(ctx, e); err != nil {
					s.logger.Warn("handle tcp log entry failed", "err", err)
				}
			}
		}
	}
}

func (s *Server) handleHTTPEntry(ctx context.Context, e *accesslogdatav3.HTTPAccessLogEntry) error {
	if e == nil {
		return nil
	}
	if s.metrics != nil {
		s.metrics.FallbackEventsTotal.WithLabelValues("http").Inc()
	}

	req := e.GetRequest()
	headers := req.GetRequestHeaders()

	srcNS, srcWL := sourceFromHTTPHeaders(headers)
	if srcNS == "" || srcWL == "" {
		ns2, wl2 := sourceFromCommonTags(e.GetCommonProperties())
		if srcNS == "" {
			srcNS = ns2
		}
		if srcWL == "" {
			srcWL = wl2
		}
	}

	authority := headerValue(headers, "x-original-authority")
	if authority == "" && req != nil {
		authority = req.GetAuthority()
	}
	return s.handleObservedDestination(ctx, "http", srcNS, srcWL, authority, 0)
}

func (s *Server) handleTCPEntry(ctx context.Context, e *accesslogdatav3.TCPAccessLogEntry) error {
	if e == nil {
		return nil
	}
	if s.metrics != nil {
		s.metrics.FallbackEventsTotal.WithLabelValues("tcp").Inc()
	}

	common := e.GetCommonProperties()
	srcNS, srcWL := sourceFromCommonTags(common)

	authority := ""
	port := uint32(0)
	if common != nil && common.GetTlsProperties() != nil {
		authority = common.GetTlsProperties().GetTlsSniHostname()
	}
	if authority == "" && common != nil {
		host, p, err := parseHostFromUpstreamCluster(common.GetUpstreamCluster())
		if err == nil {
			authority = host
			port = p
		}
	}
	return s.handleObservedDestination(ctx, "tcp", srcNS, srcWL, authority, port)
}

func (s *Server) handleObservedDestination(ctx context.Context, protocol, srcNS, srcWL, authority string, hintedPort uint32) error {
	if srcNS == "" {
		srcNS = "unknown"
	}
	if srcWL == "" {
		srcWL = "unknown"
	}

	dst, port, err := parseDestinationFromAuthority(authority, s.allowSuffix)
	if err != nil {
		s.reject(protocol, "invalid_destination")
		return err
	}
	if hintedPort != 0 && port == 0 {
		port = hintedPort
	}

	if s.policy != nil && !s.policy.NamespaceAllowed(dst.Namespace) {
		s.reject(protocol, "namespace")
		return fmt.Errorf("destination namespace rejected: %s", dst.Namespace)
	}
	if s.policy != nil && !s.policy.DestinationAllowed(dst.Namespace, dst.Service) {
		s.reject(protocol, "service")
		return fmt.Errorf("destination rejected: %s/%s", dst.Namespace, dst.Service)
	}
	if s.policy != nil && port != 0 && !s.policy.PortAllowed(port) {
		s.reject(protocol, "port")
		return fmt.Errorf("destination port rejected: %d", port)
	}

	now := time.Now()
	dep := s.store.RecordFallback(store.SourceKey{Namespace: srcNS, Workload: srcWL}, dst, protocol, now)

	s.logger.Info("fallback observed",
		"protocol", protocol,
		"sourceNamespace", srcNS,
		"sourceWorkload", srcWL,
		"destNamespace", dst.Namespace,
		"destService", dst.Service,
		"fallbackCount", dep.FallbackCount,
		"autoPatch", s.autoPatch,
	)

	if !s.autoPatch {
		return nil
	}
	if s.patcher == nil {
		return status.Error(codes.FailedPrecondition, "patcher not configured")
	}

	hostEntry := fmt.Sprintf("%s/%s", dst.Namespace, serviceFQDN(dst.Service, dst.Namespace, s.allowSuffix))
	_, err = s.patcher.EnsureHostAllowed(ctx, srcNS, srcWL, hostEntry)
	return err
}

func (s *Server) reject(protocol, reason string) {
	if s.metrics != nil {
		s.metrics.FallbackEventsRejectedTotal.WithLabelValues(protocol, reason).Inc()
	}
}

func sourceFromHTTPHeaders(headers map[string]string) (string, string) {
	srcNS := headerValue(headers, "x-source-namespace")
	srcWL := headerValue(headers, "x-source-workload")
	if srcNS == "" || srcWL == "" {
		ns2, wl2 := sourceFromPeerMetadata(headers)
		if srcNS == "" {
			srcNS = ns2
		}
		if srcWL == "" {
			srcWL = wl2
		}
	}
	return srcNS, srcWL
}

func sourceFromCommonTags(common *accesslogdatav3.AccessLogCommon) (string, string) {
	if common == nil {
		return "", ""
	}
	tags := common.GetCustomTags()
	ns := strings.TrimSpace(tags["source_namespace"])
	wl := strings.TrimSpace(tags["source_workload"])
	if ns != "" || wl != "" {
		return ns, wl
	}
	return "", ""
}

func headerValue(headers map[string]string, key string) string {
	if key == "" {
		return ""
	}
	v, ok := headers[key]
	if ok {
		return v
	}
	v, ok = headers[strings.ToLower(key)]
	if ok {
		return v
	}
	for k, vv := range headers {
		if strings.EqualFold(k, key) {
			return vv
		}
	}
	return ""
}

func sourceFromPeerMetadata(headers map[string]string) (string, string) {
	id := headerValue(headers, "x-downstream-peer-metadata-id")
	if id == "" {
		id = headerValue(headers, "x-envoy-peer-metadata-id")
	}
	id = strings.TrimSpace(id)
	if id != "" {
		parts := strings.Split(id, "~")
		if len(parts) >= 3 {
			podNS := parts[2]
			if i := strings.LastIndexByte(podNS, '.'); i > 0 && i+1 < len(podNS) {
				pod := strings.TrimSpace(podNS[:i])
				ns := strings.TrimSpace(podNS[i+1:])
				if pod != "" && ns != "" {
					return ns, pod
				}
			}
		}
	}

	raw := strings.TrimSpace(headerValue(headers, "x-envoy-peer-metadata"))
	if raw == "" {
		return "", ""
	}

	var decoded []byte
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil {
		decoded = b
	} else if b, err := base64.RawStdEncoding.DecodeString(raw); err == nil {
		decoded = b
	} else {
		return "", ""
	}

	s := strings.TrimSpace(string(decoded))
	if s == "" || !strings.HasPrefix(s, "{") {
		return "", ""
	}

	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return "", ""
	}

	getStr := func(k string) string {
		v, ok := m[k]
		if !ok || v == nil {
			return ""
		}
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
		return ""
	}

	ns := getStr("NAMESPACE")
	if ns == "" {
		ns = getStr("namespace")
	}
	wl := getStr("WORKLOAD_NAME")
	if wl == "" {
		wl = getStr("workload")
	}
	if wl == "" {
		wl = getStr("NAME")
	}
	return ns, wl
}

func parseDestinationFromAuthority(authority string, allowSuffix string) (store.DestKey, uint32, error) {
	authority = strings.TrimSpace(authority)
	if authority == "" {
		return store.DestKey{}, 0, errors.New("empty authority")
	}

	host := authority
	var port uint32
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.Contains(host[i+1:], "]") {
		p := host[i+1:]
		host = host[:i]
		if p != "" {
			n, err := parsePort(p)
			if err != nil {
				return store.DestKey{}, 0, err
			}
			port = n
		}
	}

	if allowSuffix != "" && !strings.HasSuffix(host, allowSuffix) {
		return store.DestKey{}, 0, fmt.Errorf("authority suffix not allowed: %s", authority)
	}

	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return store.DestKey{}, 0, fmt.Errorf("authority format invalid: %s", authority)
	}

	svc := parts[0]
	ns := parts[1]
	if svc == "" || ns == "" {
		return store.DestKey{}, 0, fmt.Errorf("authority missing service/namespace: %s", authority)
	}

	return store.DestKey{Namespace: ns, Service: svc}, port, nil
}

func parseHostFromUpstreamCluster(cluster string) (string, uint32, error) {
	cluster = strings.TrimSpace(cluster)
	if cluster == "" {
		return "", 0, errors.New("empty upstream cluster")
	}
	parts := strings.Split(cluster, "|")
	if len(parts) < 4 {
		return "", 0, fmt.Errorf("unexpected upstream cluster format: %s", cluster)
	}
	port, err := parsePort(parts[1])
	if err != nil {
		return "", 0, err
	}
	host := strings.TrimSpace(parts[3])
	if host == "" {
		return "", 0, fmt.Errorf("upstream cluster host missing: %s", cluster)
	}
	return host, port, nil
}

func parsePort(v string) (uint32, error) {
	n := uint64(0)
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("authority port invalid: %s", v)
		}
		n = n*10 + uint64(c-'0')
		if n > 65535 {
			return 0, fmt.Errorf("authority port out of range: %s", v)
		}
	}
	return uint32(n), nil
}

func serviceFQDN(service string, namespace string, suffix string) string {
	if strings.HasPrefix(suffix, ".") {
		return service + "." + namespace + suffix
	}
	return service + "." + namespace + "." + suffix
}
