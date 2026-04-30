package kube

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"
)

var transparentSuffixRe = regexp.MustCompile(`local suffix = "([^"]+)"`)

func EnsureTransparentFallback(ctx context.Context, dc dynamic.Interface, gvr schema.GroupVersionResource, namespace, name, suffix string, workloadSelectorLabelKey, workloadSelectorLabelValue, managedResourceLabelKey, managedResourceLabelValue string, dryRun bool) (bool, error) {
	if dc == nil {
		return false, errors.New("dynamic client is required")
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	suffix = strings.TrimSpace(suffix)
	if namespace == "" || name == "" {
		return false, errors.New("namespace and name are required")
	}
	if suffix == "" {
		return false, errors.New("suffix is required")
	}
	workloadSelectorLabelKey = strings.TrimSpace(workloadSelectorLabelKey)
	workloadSelectorLabelValue = strings.TrimSpace(workloadSelectorLabelValue)
	if workloadSelectorLabelKey == "" || workloadSelectorLabelValue == "" {
		return false, errors.New("workload selector label key and value are required")
	}

	if gvr.Group == "" {
		gvr = schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1alpha3", Resource: "envoyfilters"}
	}
	rs := dc.Resource(gvr).Namespace(namespace)

	var changed bool
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cur, err := rs.Get(ctx, name, metav1.GetOptions{})
		if err != nil && apierrors.IsNotFound(err) {
			obj, err := newTransparentFallbackEnvoyFilter(namespace, name, suffix, workloadSelectorLabelKey, workloadSelectorLabelValue, managedResourceLabelKey, managedResourceLabelValue)
			if err != nil {
				return err
			}
			changed = true
			if dryRun {
				return nil
			}
			_, err = rs.Create(ctx, obj, metav1.CreateOptions{})
			return err
		}
		if err != nil {
			return err
		}

		next, didChange, err := ensureEnvoyFilterLuaSuffix(cur, suffix)
		if err != nil {
			return err
		}
		changed = didChange
		if !didChange || dryRun {
			return nil
		}

		_, err = rs.Update(ctx, next, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return changed, fmt.Errorf("ensure transparent fallback envoyfilter: %w", err)
	}
	return changed, nil
}

func newTransparentFallbackEnvoyFilter(namespace, name, suffix, workloadSelectorLabelKey, workloadSelectorLabelValue, managedResourceLabelKey, managedResourceLabelValue string) (*unstructured.Unstructured, error) {
	labels := map[string]interface{}{}
	if managedResourceLabelKey != "" && managedResourceLabelValue != "" {
		labels[managedResourceLabelKey] = managedResourceLabelValue
	}
	selectorLabels := map[string]interface{}{
		workloadSelectorLabelKey: workloadSelectorLabelValue,
	}
	inline, err := renderTransparentFallbackLua(suffix)
	if err != nil {
		return nil, err
	}

	spec := map[string]interface{}{
		"workloadSelector": map[string]interface{}{
			"labels": selectorLabels,
		},
		"priority": int64(-10),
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
				"name":      name,
				"namespace": namespace,
				"labels":    labels,
			},
			"spec": spec,
		},
	}, nil
}

func renderTransparentFallbackLua(suffix string) (string, error) {
	type model struct {
		SuffixQuoted          string
		FallbackGatewayHost   string
		KubeSystemSuffix      string
		IstioSystemSuffix     string
		KubernetesDefaultHost string
	}
	m := model{
		SuffixQuoted:          fmt.Sprintf("%q", suffix),
		FallbackGatewayHost:   fqdn("fallback-gateway", "istio-system", suffix),
		KubeSystemSuffix:      namespaceSuffix("kube-system", suffix),
		IstioSystemSuffix:     namespaceSuffix("istio-system", suffix),
		KubernetesDefaultHost: fqdn("kubernetes", "default", suffix),
	}

	t, err := template.New("transparent_fallback_lua").Parse(transparentFallbackLuaTemplate)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, m); err != nil {
		return "", err
	}
	out := b.String()
	if strings.TrimSpace(out) == "" {
		return "", errors.New("rendered lua is empty")
	}
	return out, nil
}

func fqdn(service, namespace, suffix string) string {
	service = strings.TrimSpace(service)
	namespace = strings.TrimSpace(namespace)
	suffix = strings.TrimSpace(suffix)
	if strings.HasPrefix(suffix, ".") {
		return service + "." + namespace + suffix
	}
	return service + "." + namespace + "." + suffix
}

func namespaceSuffix(namespace, suffix string) string {
	namespace = strings.TrimSpace(namespace)
	suffix = strings.TrimSpace(suffix)
	if namespace == "" || suffix == "" {
		return ""
	}
	if strings.HasPrefix(suffix, ".") {
		return "." + namespace + suffix
	}
	return "." + namespace + "." + suffix
}

const transparentFallbackLuaTemplate = `function envoy_on_request(handle)
  local bypass = handle:headers():get("x-sidecar-operator-bypass")
  if bypass == "1" then
    return
  end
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
  if host == "{{.FallbackGatewayHost}}" then
    return
  end
  local suffix = {{.SuffixQuoted}}
  if string.sub(host, -string.len(suffix)) ~= suffix then
    return
  end
  if string.sub(host, -string.len("{{.KubeSystemSuffix}}")) == "{{.KubeSystemSuffix}}" then
    return
  end
  if string.sub(host, -string.len("{{.IstioSystemSuffix}}")) == "{{.IstioSystemSuffix}}" then
    return
  end
  if host == "{{.KubernetesDefaultHost}}" then
    return
  end
  handle:headers():replace("x-original-authority", host)
  handle:headers():replace(":authority", "{{.FallbackGatewayHost}}")
  handle:headers():replace("host", "{{.FallbackGatewayHost}}")
end
`

func ensureEnvoyFilterLuaSuffix(obj *unstructured.Unstructured, suffix string) (*unstructured.Unstructured, bool, error) {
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

		m := transparentSuffixRe.FindStringSubmatch(inline)
		if len(m) != 2 {
			return nil, false, errors.New("lua suffix anchor not found")
		}
		if m[1] == suffix {
			return obj, false, nil
		}
		typed["inline_code"] = transparentSuffixRe.ReplaceAllString(inline, fmt.Sprintf(`local suffix = "%s"`, suffix))
		value["typed_config"] = typed
		patch["value"] = value
		cp["patch"] = patch
		patches[i] = cp
		_ = unstructured.SetNestedSlice(obj.Object, patches, "spec", "configPatches")
		return obj, true, nil
	}

	return nil, false, errors.New("no matching HTTP_FILTER patch found")
}
