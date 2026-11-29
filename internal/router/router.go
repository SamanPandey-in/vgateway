// Package router maps request paths to values using a trie of path segments.
//
// Matching is by whole segments, so "/api/orders" matches "/api/orders" and
// "/api/orders/42" but not "/api/ordersX". The longest matching prefix wins.
// A Router is immutable once built: build it, then share it freely between
// goroutines. To change routes, build a new one and swap it (Module 6).
package router

import (
	"fmt"
	"strings"
)

type node[T any] struct {
	children map[string]*node[T]
	val      T
	has      bool
}

type Router[T any] struct {
	root *node[T]
}

func New[T any]() *Router[T] {
	return &Router[T]{root: &node[T]{}}
}

// Normalize returns the canonical form of a route pattern: it must start with
// "/" and has no trailing slash, except for the root route "/".
func Normalize(pattern string) (string, error) {
	if !strings.HasPrefix(pattern, "/") {
		return "", fmt.Errorf("route %q must start with /", pattern)
	}
	if strings.Contains(pattern, "//") {
		return "", fmt.Errorf("route %q contains an empty segment", pattern)
	}
	if len(pattern) > 1 {
		pattern = strings.TrimSuffix(pattern, "/")
	}
	return pattern, nil
}

// Insert registers v under pattern. Registering the same pattern twice is an error.
func (r *Router[T]) Insert(pattern string, v T) error {
	pattern, err := Normalize(pattern)
	if err != nil {
		return err
	}
	n := r.root
	for _, seg := range strings.Split(strings.Trim(pattern, "/"), "/") {
		if seg == "" { // pattern was "/"
			break
		}
		if n.children == nil {
			n.children = make(map[string]*node[T])
		}
		child := n.children[seg]
		if child == nil {
			child = &node[T]{}
			n.children[seg] = child
		}
		n = child
	}
	if n.has {
		return fmt.Errorf("route %q is already registered", pattern)
	}
	n.val, n.has = v, true
	return nil
}

// Lookup finds the longest registered prefix of path. prefixLen is how many
// bytes of path the match consumed (0 for the root route), so path[prefixLen:]
// is the remainder. Lookup does not allocate.
func (r *Router[T]) Lookup(path string) (v T, prefixLen int, ok bool) {
	n := r.root
	if n.has {
		v, ok = n.val, true
	}
	i := 0
	for i < len(path) {
		if path[i] == '/' {
			i++
			continue
		}
		j := i
		for j < len(path) && path[j] != '/' {
			j++
		}
		child := n.children[path[i:j]] // slicing a string does not allocate
		if child == nil {
			break
		}
		n, i = child, j
		if n.has {
			v, prefixLen, ok = n.val, j, true
		}
	}
	return v, prefixLen, ok
}
