package kube

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"
)

var transparentSuffixRe = regexp.MustCompile(`local suffix = "([^"]+)"`)

func EnsureTransparentFallbackSuffix(ctx context.Context, dc dynamic.Interface, gvr schema.GroupVersionResource, namespace, name, suffix string, dryRun bool) (bool, error) {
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

	if gvr.Group == "" {
		gvr = schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1alpha3", Resource: "envoyfilters"}
	}
	rs := dc.Resource(gvr).Namespace(namespace)

	var changed bool
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cur, err := rs.Get(ctx, name, metav1.GetOptions{})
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
		return changed, fmt.Errorf("ensure transparent fallback suffix: %w", err)
	}
	return changed, nil
}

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
