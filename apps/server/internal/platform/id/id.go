package id

import (
	"fmt"
	"sync"
	"time"
)

type Generator struct {
	mu      sync.Mutex
	lastMS  int64
	counter uint64
}

func NewGenerator() *Generator {
	return &Generator{}
}

func (g *Generator) New(prefix string) string {
	g.mu.Lock()
	defer g.mu.Unlock()

	nowMS := time.Now().UTC().UnixMilli()
	if nowMS == g.lastMS {
		g.counter++
	} else {
		g.lastMS = nowMS
		g.counter = 1
	}

	return fmt.Sprintf("%s_%d_%06d", prefix, nowMS, g.counter)
}
