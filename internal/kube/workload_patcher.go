package kube

import (
	"context"
	"fmt"
	"strings"
)

type WorkloadPatcher struct {
	sidecar     *SidecarPatcher
	envoyfilter *EnvoyFilterPatcher
}

func NewWorkloadPatcher(sidecar *SidecarPatcher, envoyfilter *EnvoyFilterPatcher) *WorkloadPatcher {
	return &WorkloadPatcher{
		sidecar:     sidecar,
		envoyfilter: envoyfilter,
	}
}

func (p *WorkloadPatcher) EnsureHostAllowed(ctx context.Context, sourceNamespace, sourceWorkload, hostEntry string) (bool, error) {
	return p.EnsureHostsAllowed(ctx, sourceNamespace, sourceWorkload, []string{hostEntry})
}

func (p *WorkloadPatcher) EnsureHostsAllowed(ctx context.Context, sourceNamespace, sourceWorkload string, hostEntries []string) (bool, error) {
	changed := false
	if len(hostEntries) == 0 {
		return changed, nil
	}

	if p.sidecar != nil {
		c1, err := p.sidecar.EnsureHostsAllowed(ctx, sourceNamespace, sourceWorkload, hostEntries)
		if err != nil {
			return changed, err
		}
		changed = changed || c1
	}

	if p.envoyfilter != nil {
		uniq := make(map[string]struct{}, len(hostEntries))
		hosts := make([]string, 0, len(hostEntries))
		for _, hostEntry := range hostEntries {
			host := hostEntry
			if i := strings.IndexByte(hostEntry, '/'); i >= 0 && i+1 < len(hostEntry) {
				host = hostEntry[i+1:]
			}
			host = strings.TrimSpace(host)
			if host == "" {
				return changed, fmt.Errorf("invalid host entry: %q", hostEntry)
			}
			if _, ok := uniq[host]; ok {
				continue
			}
			uniq[host] = struct{}{}
			hosts = append(hosts, host)
		}
		c2, err := p.envoyfilter.EnsureBypassHosts(ctx, sourceNamespace, sourceWorkload, hosts)
		if err != nil {
			return changed, err
		}
		changed = changed || c2
	}

	return changed, nil
}
