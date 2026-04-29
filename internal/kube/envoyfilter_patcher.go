package kube

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"text/template"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"
)

type EnvoyFilterPatcherConfig struct {
	DryRun                    bool
	GVR                       schema.GroupVersionResource
	ManagedResourceLabelKey   string
	ManagedResourceLabelValue string
	ManagedWorkloadLabelKey   string
	ManagedWorkloadLabelValue string
	WorkloadSelectorLabelKey  string
}

type EnvoyFilterPatcher struct {
	dc                        dynamic.Interface
	dryRun                    bool
	gvr                       schema.GroupVersionResource
	managedResourceLabelKey   string
	managedResourceLabelValue string
	managedWorkloadLabelKey   string
	managedWorkloadLabelValue string
	workloadSelectorLabelKey  string
}

func NewEnvoyFilterPatcher(dc dynamic.Interface, cfg EnvoyFilterPatcherConfig) *EnvoyFilterPatcher {
	gvr := cfg.GVR
	if gvr.Group == "" {
		gvr = schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1alpha3", Resource: "envoyfilters"}
	}
	return &EnvoyFilterPatcher{
		dc:                        dc,
		dryRun:                    cfg.DryRun,
		gvr:                       gvr,
		managedResourceLabelKey:   cfg.ManagedResourceLabelKey,
		managedResourceLabelValue: cfg.ManagedResourceLabelValue,
		managedWorkloadLabelKey:   cfg.ManagedWorkloadLabelKey,
		managedWorkloadLabelValue: cfg.ManagedWorkloadLabelValue,
		workloadSelectorLabelKey:  cfg.WorkloadSelectorLabelKey,
	}
}

func (p *EnvoyFilterPatcher) EnsureBypassHost(ctx context.Context, sourceNamespace, sourceWorkload, host string) (bool, error) {
	return p.EnsureBypassHosts(ctx, sourceNamespace, sourceWorkload, []string{host})
}

func (p *EnvoyFilterPatcher) EnsureBypassHosts(ctx context.Context, sourceNamespace, sourceWorkload string, hosts []string) (bool, error) {
	if sourceNamespace == "" || sourceWorkload == "" {
		return false, errors.New("source namespace and workload are required")
	}
	clean := cleanStrings(hosts)
	if len(clean) == 0 {
		return false, errors.New("hosts are required")
	}

	rs := p.dc.Resource(p.gvr).Namespace(sourceNamespace)
	targetName := bypassEnvoyFilterName(sourceWorkload)

	var changed bool
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cur, err := rs.Get(ctx, targetName, metav1.GetOptions{})
		if err != nil {
			obj := newBypassEnvoyFilter(sourceNamespace, sourceWorkload, p.workloadSelectorLabelKey, p.managedWorkloadLabelKey, p.managedWorkloadLabelValue, p.managedResourceLabelKey, p.managedResourceLabelValue)
			next, didChange, err2 := ensureEnvoyFilterBypassHosts(obj, clean)
			if err2 != nil {
				return err2
			}
			changed = didChange
			if p.dryRun {
				return nil
			}
			_, err2 = rs.Create(ctx, next, metav1.CreateOptions{})
			return err2
		}

		next, didChange, err := ensureEnvoyFilterBypassHosts(cur, clean)
		if err != nil {
			return err
		}
		changed = didChange
		if !didChange || p.dryRun {
			return nil
		}
		_, err = rs.Update(ctx, next, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return changed, fmt.Errorf("update envoyfilter: %w", err)
	}
	return changed, nil
}

func bypassEnvoyFilterName(workload string) string {
	return dns1123Name("sco-bypass-", workload)
}

func newBypassEnvoyFilter(namespace, workload, selectorLabelKey, managedWorkloadLabelKey, managedWorkloadLabelValue, managedResourceLabelKey, managedResourceLabelValue string) *unstructured.Unstructured {
	labels := map[string]interface{}{
		"sidecar-operator.io/source-workload": workload,
	}
	if managedResourceLabelKey != "" && managedResourceLabelValue != "" {
		labels[managedResourceLabelKey] = managedResourceLabelValue
	}

	selectorLabels := map[string]interface{}{
		selectorLabelKey: workload,
	}
	if managedWorkloadLabelKey != "" && managedWorkloadLabelValue != "" {
		selectorLabels[managedWorkloadLabelKey] = managedWorkloadLabelValue
	}

	inline, _ := renderBypassLua(nil)
	if inline == "" {
		inline = "function envoy_on_request(handle)\n  local authority = handle:headers():get(\":authority\")\n  if authority == nil then\n    authority = handle:headers():get(\"host\")\n  end\n  if authority == nil or authority == \"\" then\n    return\n  end\n  local host = authority\n  local m_host, m_port = string.match(authority, \"^(.*):(%d+)$\")\n  if m_host ~= nil and m_port ~= nil then\n    host = m_host\n  end\n  local bypass = {}\n  if bypass[host] then\n    handle:headers():replace(\"x-sidecar-operator-bypass\", \"1\")\n    return\n  end\nend\n"
	}

	spec := map[string]interface{}{
		"priority": int64(100),
		"workloadSelector": map[string]interface{}{
			"labels": selectorLabels,
		},
		"configPatches": []interface{}{
			map[string]interface{}{
				"applyTo": "HTTP_FILTER",
				"match": map[string]interface{}{
					"context": "SIDECAR_OUTBOUND",
					"listener": map[string]interface{}{
						"filterChain": map[string]interface{}{
							"filter": map[string]interface{}{
								"name": "envoy.filters.network.http_connection_manager",
								"subFilter": map[string]interface{}{
									"name": "envoy.filters.http.router",
								},
							},
						},
					},
				},
				"patch": map[string]interface{}{
					"operation": "INSERT_FIRST",
					"value": map[string]interface{}{
						"name": "envoy.filters.http.lua",
						"typed_config": map[string]interface{}{
							"@type":       "type.googleapis.com/envoy.extensions.filters.http.lua.v3.Lua",
							"inline_code": inline,
						},
					},
				},
			},
		},
	}

	return &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "networking.istio.io/v1alpha3",
			"kind":       "EnvoyFilter",
			"metadata": map[string]interface{}{
				"name":      bypassEnvoyFilterName(workload),
				"namespace": namespace,
				"labels":    labels,
			},
			"spec": spec,
		},
	}
}

var bypassHostRe = regexp.MustCompile(`bypass\["([^"]+)"\]\s*=\s*true`)

func ensureEnvoyFilterBypassHosts(obj *unstructured.Unstructured, hosts []string) (*unstructured.Unstructured, bool, error) {
	clean := cleanStrings(hosts)
	if len(clean) == 0 {
		return obj, false, nil
	}

	patches, found, err := unstructured.NestedSlice(obj.Object, "spec", "configPatches")
	if err != nil {
		return nil, false, err
	}
	if !found || len(patches) == 0 {
		return nil, false, errors.New("spec.configPatches missing")
	}

	for i := range patches {
		cp, ok := patches[i].(map[string]interface{})
		if !ok {
			continue
		}
		if cp["applyTo"] != "HTTP_FILTER" {
			continue
		}

		patch, ok := cp["patch"].(map[string]interface{})
		if !ok {
			continue
		}
		value, ok := patch["value"].(map[string]interface{})
		if !ok {
			continue
		}
		typed, ok := value["typed_config"].(map[string]interface{})
		if !ok {
			continue
		}
		inline, ok := typed["inline_code"].(string)
		if !ok || inline == "" {
			continue
		}

		existing := parseBypassHosts(inline)
		exists := make(map[string]struct{}, len(existing))
		for _, h := range existing {
			exists[h] = struct{}{}
		}

		var missing []string
		for _, h := range clean {
			if _, ok := exists[h]; ok {
				continue
			}
			missing = append(missing, h)
		}
		if len(missing) == 0 {
			return obj, false, nil
		}

		all := append([]string{}, existing...)
		all = append(all, missing...)
		all = cleanStrings(all)
		sort.Strings(all)
		nextInline, err := renderBypassLua(all)
		if err != nil {
			return nil, false, err
		}
		typed["inline_code"] = nextInline
		value["typed_config"] = typed
		patch["value"] = value
		cp["patch"] = patch
		patches[i] = cp
		_ = unstructured.SetNestedSlice(obj.Object, patches, "spec", "configPatches")
		return obj, true, nil
	}

	return nil, false, errors.New("no matching HTTP_FILTER patch with inline_code found")
}

func parseBypassHosts(inline string) []string {
	matches := bypassHostRe.FindAllStringSubmatch(inline, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) != 2 {
			continue
		}
		h := strings.TrimSpace(m[1])
		if h == "" {
			continue
		}
		out = append(out, h)
	}
	return cleanStrings(out)
}

func renderBypassLua(hosts []string) (string, error) {
	type model struct {
		Hosts []string
	}
	t, err := template.New("bypass_lua").Parse(bypassLuaTemplate)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, model{Hosts: hosts}); err != nil {
		return "", err
	}
	out := b.String()
	if strings.TrimSpace(out) == "" {
		return "", errors.New("rendered lua is empty")
	}
	return out, nil
}

const bypassLuaTemplate = `function envoy_on_request(handle)
  local authority = handle:headers():get(":authority")
  if authority == nil then
    authority = handle:headers():get("host")
  end
  if authority == nil or authority == "" then
    return
  end
  local host = authority
  local m_host, m_port = string.match(authority, "^(.*):(%d+)$")
  if m_host ~= nil and m_port ~= nil then
    host = m_host
  end
  local bypass = {}{{- range .Hosts }}
  bypass["{{ . }}"] = true{{- end }}
  if bypass[host] then
    handle:headers():replace("x-sidecar-operator-bypass", "1")
    return
  end
end
`
