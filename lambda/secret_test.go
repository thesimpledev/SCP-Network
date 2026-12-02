package main

import (
	"context"
	"errors"
	"testing"
)

func TestSecretIsFetchedOnceAndReused(t *testing.T) {
	fetches := 0
	cache := &secretCache{fetch: func(context.Context) (string, error) {
		fetches++
		return "sk-example", nil
	}}
	for range 3 {
		got, err := cache.get(context.Background())
		if err != nil || got != "sk-example" {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	if fetches != 1 {
		t.Errorf("fetched %d times", fetches)
	}
}

func TestFailedSecretFetchIsNotCached(t *testing.T) {
	fetches := 0
	cache := &secretCache{fetch: func(context.Context) (string, error) {
		fetches++
		if fetches == 1 {
			return "", errors.New("throttled")
		}
		return "sk-example", nil
	}}
	if got, err := cache.get(context.Background()); err == nil || got != "" {
		t.Fatalf("first call: got %q, %v", got, err)
	}
	if got, err := cache.get(context.Background()); err != nil || got != "sk-example" {
		t.Fatalf("second call: got %q, %v", got, err)
	}
}

func TestEmptySecretIsAnError(t *testing.T) {
	cache := &secretCache{fetch: func(context.Context) (string, error) { return "", nil }}
	if _, err := cache.get(context.Background()); err == nil {
		t.Fatal("empty secret accepted")
	}
}
