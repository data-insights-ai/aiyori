// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package docker

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// serverLabel names the server a container belongs to; the proxy sets it
// at create and requires it of every container a server touches.
const serverLabel = "aiyori.sandbox.server"

// maxContainers is how many containers a server may have at once: its
// one sandbox and, while it makes it, OpenSandbox's helper of execd.
const maxContainers = 2

// allowedHost are the host settings a create may give a value; any other
// must be empty, in any spelling.
var allowedHost = []string{
	"NetworkMode", "Runtime", "SecurityOpt", "PortBindings", "CapDrop", "PidsLimit", "Memory", "MemorySwap",
	"NanoCpus", "AutoRemove", "Init", "StorageOpt",
}

// nullOnly are host settings that, even empty, change what a container
// may do: an empty list unmasks the host's kernel files.
var nullOnly = []string{"MaskedPaths", "ReadonlyPaths"}

// create allows a container of an allowed image on network with the
// sandboxes' runtime, bounded limits and nothing that reaches the host,
// and stamps it as network's. Docker reads a create with encoding/json
// v1, names in any case and the last of a name winning, so no object may
// hold two names that differ only in case, and every name is looked up
// in any case. What is forwarded is the checked body as the proxy
// encodes it.
func (p *Proxy) create(r *http.Request, network string) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxCreate+1))
	if err != nil || len(body) > maxCreate {
		return errors.New("create: the request cannot be read")
	}
	var top map[string]any
	if err := json.Unmarshal(body, &top); err != nil {
		return fmt.Errorf("create: %w", err)
	}
	if err := unambiguous(top); err != nil {
		return err
	}
	if err := p.content(top, network); err != nil {
		return err
	}
	if err := p.room(r.Context(), network); err != nil {
		return err
	}
	checked, err := json.Marshal(top)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(checked))
	r.ContentLength = int64(len(checked))
	r.Header.Set("Content-Length", strconv.Itoa(len(checked)))
	return nil
}

// content checks a create's image, networks and host settings, and
// stamps its labels and limits.
func (p *Proxy) content(top map[string]any, network string) error {
	image, _ := field(top, "Image").(string)
	if !slices.Contains(p.cfg.Images, image) {
		return fmt.Errorf("create: image %q is not allowed", image)
	}
	if err := endpoints(field(top, "NetworkingConfig"), network); err != nil {
		return err
	}
	labels, ok := field(top, "Labels").(map[string]any)
	if !ok {
		labels = map[string]any{}
	}
	for key := range labels {
		if strings.EqualFold(key, serverLabel) {
			return fmt.Errorf("create: label %q is the proxy's", key)
		}
	}
	labels[serverLabel] = network
	setField(top, "Labels", labels)
	host, ok := field(top, "HostConfig").(map[string]any)
	if !ok {
		return errors.New("create: no HostConfig")
	}
	if err := p.host(host, network); err != nil {
		return err
	}
	return p.limits(host)
}

// endpoints allows only network, with no settings of its own.
func endpoints(networking any, network string) error {
	if networking == nil {
		return nil
	}
	m, ok := networking.(map[string]any)
	if !ok {
		return errors.New("create: NetworkingConfig is not an object")
	}
	for key, v := range m {
		if !strings.EqualFold(key, "EndpointsConfig") && !empty(v) {
			return fmt.Errorf("create: NetworkingConfig.%s is not allowed", key)
		}
	}
	all, _ := field(m, "EndpointsConfig").(map[string]any)
	for name, settings := range all {
		if name != network || !empty(settings) {
			return fmt.Errorf("create: endpoint %q with settings is not allowed", name)
		}
	}
	return nil
}

// host checks the host settings.
func (p *Proxy) host(host map[string]any, network string) error {
	for key, v := range host {
		switch {
		case foldIn(key, nullOnly):
			if v != nil {
				return fmt.Errorf("create: HostConfig.%s is not allowed", key)
			}
		case !foldIn(key, allowedHost) && !empty(v):
			return fmt.Errorf("create: HostConfig.%s is not allowed", key)
		}
	}
	mode, _ := field(host, "NetworkMode").(string)
	runtime, _ := field(host, "Runtime").(string)
	if mode != network || runtimeOf(runtime) != p.cfg.Runtime {
		return fmt.Errorf("create: network %q with runtime %q is not allowed", mode, runtime)
	}
	opts, _ := field(host, "SecurityOpt").([]any)
	for _, opt := range opts {
		if s, _ := opt.(string); s != "no-new-privileges" && s != "no-new-privileges=true" && s != "no-new-privileges:true" {
			return fmt.Errorf("create: security option %v is not allowed", opt)
		}
	}
	bindings, _ := field(host, "PortBindings").(map[string]any)
	for port, list := range bindings {
		items, _ := list.([]any)
		for _, item := range items {
			b, _ := item.(map[string]any)
			if ip, _ := field(b, "HostIp").(string); ip != "127.0.0.1" {
				return fmt.Errorf("create: port %s on %q is not allowed", port, ip)
			}
		}
	}
	return nil
}

// limits requires CPU, memory, processes and storage within the
// capacity, and gives a container that names none (OpenSandbox's helper
// of execd) the least a sandbox gets.
func (p *Proxy) limits(host map[string]any) error {
	for _, l := range []struct {
		name     string
		max, def float64
	}{
		{"Memory", float64(p.cfg.MaxMemory), minMemory},
		{"NanoCpus", float64(p.cfg.MaxNanoCPUs), minNanoCPUs},
		{"PidsLimit", float64(p.cfg.MaxPids), minPids},
	} {
		v := field(host, l.name)
		if v == nil {
			setField(host, l.name, l.def)
			continue
		}
		if n, ok := v.(float64); !ok || n <= 0 || n > l.max {
			return fmt.Errorf("create: HostConfig.%s %v is not within the capacity", l.name, v)
		}
	}
	if err := p.storage(host); err != nil {
		return err
	}
	// Swap equal to the memory: none beyond it.
	swap := field(host, "MemorySwap")
	if swap == nil {
		setField(host, "MemorySwap", field(host, "Memory"))
	} else if swap != field(host, "Memory") {
		return fmt.Errorf("create: HostConfig.MemorySwap %v is not the memory", swap)
	}
	return nil
}

// storage bounds the writable layer at MaxStorage: a create may name a
// smaller size in bytes and nothing else; one that names none gets
// MaxStorage. Without MaxStorage a create names no storage option.
func (p *Proxy) storage(host map[string]any) error {
	opts, ok := field(host, "StorageOpt").(map[string]any)
	if !ok && !empty(field(host, "StorageOpt")) {
		return errors.New("create: HostConfig.StorageOpt is not an object")
	}
	if p.cfg.MaxStorage <= 0 {
		if len(opts) > 0 {
			return errors.New("create: HostConfig.StorageOpt is not allowed")
		}
		return nil
	}
	for key, v := range opts {
		s, _ := v.(string)
		n, err := strconv.ParseInt(s, 10, 64)
		if key != "size" || err != nil || n <= 0 || n > p.cfg.MaxStorage {
			return fmt.Errorf("create: HostConfig.StorageOpt %s=%v is not within the capacity", key, v)
		}
	}
	if len(opts) == 0 {
		setField(host, "StorageOpt", map[string]any{"size": strconv.FormatInt(p.cfg.MaxStorage, 10)})
	}
	return nil
}

// The limits of a container that names none: 64 MiB, a tenth of a core,
// 64 processes.
const (
	minMemory   = 64 << 20
	minNanoCPUs = 1e8
	minPids     = 64
)

// room refuses a create while network's server has its containers.
func (p *Proxy) room(ctx context.Context, network string) error {
	var mine []struct{ ID string }
	filter := `{"label":["` + serverLabel + "=" + network + `"]}`
	if err := p.get(ctx, "/containers/json?all=1&filters="+url.QueryEscape(filter), &mine); err != nil {
		return err
	}
	if len(mine) >= maxContainers {
		return fmt.Errorf("create: %s has %d containers already", network, len(mine))
	}
	return nil
}

// Bounds of a create's names, far above what OpenSandbox sends.
const (
	maxKeysPerObject = 256
	maxKeys          = 4096
)

// unambiguous refuses an object anywhere in v with two names that differ
// only in case: Docker would take the last, the proxy might check the
// other. It also bounds the names, so a body cannot make it work long.
func unambiguous(v any) error {
	total := 0
	return walk(v, &total)
}

func walk(v any, total *int) error {
	switch t := v.(type) {
	case map[string]any:
		if *total += len(t); len(t) > maxKeysPerObject || *total > maxKeys {
			return errors.New("create: too many names")
		}
		seen := make(map[string]string, len(t))
		for key, child := range t {
			folded := fold(key)
			if other, ok := seen[folded]; ok {
				return fmt.Errorf("create: %q and %q are one name to Docker", other, key)
			}
			seen[folded] = key
			if err := walk(child, total); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range t {
			if err := walk(child, total); err != nil {
				return err
			}
		}
	}
	return nil
}

// fold is s with each rune as the smallest of its case folding orbit, so
// two names fold alike exactly when strings.EqualFold holds.
func fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		b.WriteRune(least)
	}
	return b.String()
}

// field is m's value of name in any case; unambiguous made it the only
// one.
func field(m map[string]any, name string) any {
	for key, v := range m {
		if strings.EqualFold(key, name) {
			return v
		}
	}
	return nil
}

// setField sets name in m, in its spelling there if it has one.
func setField(m map[string]any, name string, v any) {
	for key := range m {
		if strings.EqualFold(key, name) {
			m[key] = v
			return
		}
	}
	m[name] = v
}

func foldIn(key string, names []string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, key) })
}

// empty reports whether a value is absent in effect: null, false, zero,
// an empty string, list or object.
func empty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case bool:
		return !t
	case float64:
		return t == 0
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// runtimeOf is Docker's default, runc, for no runtime: the sandboxes'
// runsc is always named.
func runtimeOf(name string) string {
	if name == "" {
		return "runc"
	}
	return name
}
