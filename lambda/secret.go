package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// secretCache holds a secret for the life of the Lambda container. A failed
// fetch is not remembered, so the next request tries again.
type secretCache struct {
	fetch func(ctx context.Context) (string, error)

	mu    sync.Mutex
	value string
}

func (c *secretCache) get(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.value != "" {
		return c.value, nil
	}
	value, err := c.fetch(ctx)
	if err != nil {
		return "", fmt.Errorf("fetch secret: %w", err)
	}
	if value == "" {
		return "", errors.New("fetch secret: secret is empty")
	}
	c.value = value
	return value, nil
}
