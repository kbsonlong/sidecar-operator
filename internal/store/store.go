package store

import (
	"sync"
	"time"
)

type SourceKey struct {
	Namespace string
	Workload  string
}

type DestKey struct {
	Namespace string
	Service   string
}

type Dependency struct {
	Source        SourceKey
	Destination   DestKey
	Protocol      string
	FirstSeen     time.Time
	LastSeen      time.Time
	FallbackCount uint64
	State         string
}

type Store interface {
	RecordFallback(src SourceKey, dst DestKey, protocol string, now time.Time) Dependency
}

type inMemory struct {
	mu   sync.Mutex
	data map[SourceKey]map[DestKey]Dependency
}

func NewInMemory() Store {
	return &inMemory{data: make(map[SourceKey]map[DestKey]Dependency)}
}

func (s *inMemory) RecordFallback(src SourceKey, dst DestKey, protocol string, now time.Time) Dependency {
	s.mu.Lock()
	defer s.mu.Unlock()

	dstMap, ok := s.data[src]
	if !ok {
		dstMap = make(map[DestKey]Dependency)
		s.data[src] = dstMap
	}

	d, ok := dstMap[dst]
	if !ok {
		d = Dependency{
			Source:      src,
			Destination: dst,
			Protocol:    protocol,
			FirstSeen:   now,
			LastSeen:    now,
			State:       "Proposed",
		}
	}
	d.LastSeen = now
	d.Protocol = protocol
	d.FallbackCount++
	dstMap[dst] = d
	return d
}
