package policy

import (
	"errors"
	"strconv"
	"strings"
)

type Config struct {
	AllowDomainSuffix string
	AllowNamespaces   map[string]struct{}
	AllowDestinations map[DestinationKey]struct{}
	AllowPorts        map[uint32]struct{}
}

type DestinationKey struct {
	Namespace string
	Service   string
}

type Policy struct {
	allowSuffix string
	allowNS     map[string]struct{}
	allowDst    map[DestinationKey]struct{}
	allowPorts  map[uint32]struct{}
}

func New(cfg Config) (*Policy, error) {
	if strings.TrimSpace(cfg.AllowDomainSuffix) == "" {
		return nil, errors.New("allow domain suffix is required")
	}
	return &Policy{
		allowSuffix: strings.TrimSpace(cfg.AllowDomainSuffix),
		allowNS:     cfg.AllowNamespaces,
		allowDst:    cfg.AllowDestinations,
		allowPorts:  cfg.AllowPorts,
	}, nil
}

func ParseCSV(v string) map[string]struct{} {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	out := make(map[string]struct{})
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		out[s] = struct{}{}
	}
	return out
}

func ParseDestinationsCSV(v string) (map[DestinationKey]struct{}, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	out := make(map[DestinationKey]struct{})
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		parts := strings.Split(s, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, errors.New("allow-destinations must be comma-separated namespace/service")
		}
		out[DestinationKey{Namespace: parts[0], Service: parts[1]}] = struct{}{}
	}
	return out, nil
}

func ParsePortsCSV(v string) (map[uint32]struct{}, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	out := make(map[uint32]struct{})
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		n, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return nil, errors.New("allow-ports must be comma-separated integers")
		}
		out[uint32(n)] = struct{}{}
	}
	return out, nil
}

func (p *Policy) AllowedSuffix() string {
	return p.allowSuffix
}

func (p *Policy) NamespaceAllowed(ns string) bool {
	if p.allowNS == nil {
		return true
	}
	_, ok := p.allowNS[ns]
	return ok
}

func (p *Policy) DestinationAllowed(ns, svc string) bool {
	if p.allowDst == nil {
		return true
	}
	_, ok := p.allowDst[DestinationKey{Namespace: ns, Service: svc}]
	return ok
}

func (p *Policy) PortAllowed(port uint32) bool {
	if p.allowPorts == nil {
		return true
	}
	_, ok := p.allowPorts[port]
	return ok
}
