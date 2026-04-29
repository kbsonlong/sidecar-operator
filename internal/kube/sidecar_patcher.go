package kube

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"
)

type SidecarPatcherConfig struct {
	DryRun                    bool
	GVR                       schema.GroupVersionResource
	BaseHosts                 []string
	ManagedResourceLabelKey   string
	ManagedResourceLabelValue string
	ManagedWorkloadLabelKey   string
	ManagedWorkloadLabelValue string
	WorkloadSelectorLabelKey  string
}

type SidecarPatcher struct {
	dc                        dynamic.Interface
	dryRun                    bool
	gvr                       schema.GroupVersionResource
	baseHosts                 []string
	managedResourceLabelKey   string
	managedResourceLabelValue string
	managedWorkloadLabelKey   string
	managedWorkloadLabelValue string
	workloadSelectorLabelKey  string
}

func NewSidecarPatcher(dc dynamic.Interface, cfg SidecarPatcherConfig) *SidecarPatcher {
	gvr := cfg.GVR
	if gvr.Group == "" {
		gvr = schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1beta1", Resource: "sidecars"}
	}
	return &SidecarPatcher{
		dc:                        dc,
		dryRun:                    cfg.DryRun,
		gvr:                       gvr,
		baseHosts:                 cleanStrings(cfg.BaseHosts),
		managedResourceLabelKey:   cfg.ManagedResourceLabelKey,
		managedResourceLabelValue: cfg.ManagedResourceLabelValue,
		managedWorkloadLabelKey:   cfg.ManagedWorkloadLabelKey,
		managedWorkloadLabelValue: cfg.ManagedWorkloadLabelValue,
		workloadSelectorLabelKey:  cfg.WorkloadSelectorLabelKey,
	}
}

func (p *SidecarPatcher) EnsureHostAllowed(ctx context.Context, sourceNamespace, sourceWorkload, host string) (bool, error) {
	return p.EnsureHostsAllowed(ctx, sourceNamespace, sourceWorkload, []string{host})
}

func (p *SidecarPatcher) EnsureHostsAllowed(ctx context.Context, sourceNamespace, sourceWorkload string, hosts []string) (bool, error) {
	if sourceNamespace == "" || sourceWorkload == "" {
		return false, errors.New("source namespace and workload are required")
	}

	mergedHosts := append([]string{}, p.baseHosts...)
	mergedHosts = append(mergedHosts, hosts...)
	mergedHosts = cleanStrings(mergedHosts)
	if len(mergedHosts) == 0 {
		return false, errors.New("hosts are required")
	}

	rs := p.dc.Resource(p.gvr).Namespace(sourceNamespace)
	name := managedSidecarName(sourceWorkload)

	var changed bool
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cur, err := rs.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			obj := newManagedSidecar(sourceNamespace, sourceWorkload, p.workloadSelectorLabelKey, p.managedWorkloadLabelKey, p.managedWorkloadLabelValue, p.managedResourceLabelKey, p.managedResourceLabelValue, mergedHosts)
			changed = true
			if p.dryRun {
				return nil
			}
			_, err = rs.Create(ctx, obj, metav1.CreateOptions{})
			return err
		}

		next, didChange, err := ensureSidecarHosts(cur, mergedHosts)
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
		return changed, fmt.Errorf("update sidecar: %w", err)
	}
	return changed, nil
}

var nonDNS1123 = regexp.MustCompile(`[^a-z0-9-]+`)

func managedSidecarName(workload string) string {
	return dns1123Name("sco-egress-", workload)
}

func dns1123Name(prefix, workload string) string {
	w := strings.ToLower(strings.TrimSpace(workload))
	if w == "" {
		w = "workload"
	}
	w = strings.ReplaceAll(w, "_", "-")
	w = nonDNS1123.ReplaceAllString(w, "-")
	w = strings.Trim(w, "-")
	if w == "" {
		w = "workload"
	}
	name := prefix + w
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}
	return name
}

func newManagedSidecar(namespace, workload, selectorLabelKey, managedWorkloadLabelKey, managedWorkloadLabelValue, managedResourceLabelKey, managedResourceLabelValue string, hosts []string) *unstructured.Unstructured {
	selectorLabels := map[string]interface{}{
		selectorLabelKey: workload,
	}
	if managedWorkloadLabelKey != "" && managedWorkloadLabelValue != "" {
		selectorLabels[managedWorkloadLabelKey] = managedWorkloadLabelValue
	}

	labels := map[string]interface{}{
		"sidecar-operator.io/source-workload": workload,
	}
	if managedResourceLabelKey != "" && managedResourceLabelValue != "" {
		labels[managedResourceLabelKey] = managedResourceLabelValue
	}

	hosts = cleanStrings(hosts)
	sort.Strings(hosts)

	return &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "networking.istio.io/v1beta1",
			"kind":       "Sidecar",
			"metadata": map[string]interface{}{
				"name":      managedSidecarName(workload),
				"namespace": namespace,
				"labels":    labels,
			},
			"spec": map[string]interface{}{
				"workloadSelector": map[string]interface{}{
					"labels": selectorLabels,
				},
				"outboundTrafficPolicy": map[string]interface{}{
					"mode": "REGISTRY_ONLY",
				},
				"egress": []interface{}{
					map[string]interface{}{
						"hosts": stringSliceToInterfaceSlice(hosts),
					},
				},
			},
		},
	}
}

func ensureSidecarHosts(obj *unstructured.Unstructured, hosts []string) (*unstructured.Unstructured, bool, error) {
	clean := cleanStrings(hosts)
	if len(clean) == 0 {
		return obj, false, nil
	}

	spec, _, err := unstructured.NestedMap(obj.Object, "spec")
	if err != nil {
		return nil, false, err
	}

	egress, found, err := unstructured.NestedSlice(spec, "egress")
	if err != nil {
		return nil, false, err
	}
	if !found || len(egress) == 0 {
		sort.Strings(clean)
		egress = []interface{}{
			map[string]interface{}{
				"hosts": stringSliceToInterfaceSlice(clean),
			},
		}
		spec["egress"] = egress
		obj.Object["spec"] = spec
		return obj, true, nil
	}

	first, ok := egress[0].(map[string]interface{})
	if !ok {
		return nil, false, errors.New("spec.egress[0] is not an object")
	}

	hostsAny, ok := first["hosts"]
	if !ok || hostsAny == nil {
		sort.Strings(clean)
		first["hosts"] = stringSliceToInterfaceSlice(clean)
		egress[0] = first
		spec["egress"] = egress
		obj.Object["spec"] = spec
		return obj, true, nil
	}

	existing, ok := hostsAny.([]interface{})
	if !ok {
		return nil, false, errors.New("spec.egress[0].hosts is not a list")
	}

	exists := make(map[string]struct{}, len(existing))
	for _, v := range existing {
		if s, ok := v.(string); ok && s != "" {
			exists[s] = struct{}{}
		}
	}

	add := make([]string, 0, len(clean))
	for _, h := range clean {
		if _, ok := exists[h]; ok {
			continue
		}
		add = append(add, h)
	}
	if len(add) == 0 {
		return obj, false, nil
	}

	sort.Strings(add)
	first["hosts"] = append(existing, stringSliceToInterfaceSlice(add)...)
	egress[0] = first
	spec["egress"] = egress
	obj.Object["spec"] = spec
	return obj, true, nil
}

func stringSliceToInterfaceSlice(in []string) []interface{} {
	out := make([]interface{}, 0, len(in))
	for _, s := range in {
		out = append(out, s)
	}
	return out
}

func cleanStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}
