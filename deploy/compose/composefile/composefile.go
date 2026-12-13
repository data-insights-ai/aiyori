// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package composefile reads the Compose files of deploy/compose: for the
// tests that check what they promise (deploy/compose) and for those that
// run a role with the settings Compose gives it (internal/app).
package composefile

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Service is what the tests read of a service.
type Service struct {
	Image       string         `yaml:"image"`
	User        string         `yaml:"user"`
	ReadOnly    bool           `yaml:"read_only"`
	CapDrop     []string       `yaml:"cap_drop"`
	CapAdd      []string       `yaml:"cap_add"`
	SecurityOpt []string       `yaml:"security_opt"`
	Ports       []string       `yaml:"ports"`
	NetworkMode string         `yaml:"network_mode"`
	Privileged  bool           `yaml:"privileged"`
	Networks    yaml.Node      `yaml:"networks"`
	Environment map[string]any `yaml:"environment"`
	Volumes     []string       `yaml:"volumes"`
	Command     []string       `yaml:"command"`
	Tmpfs       []string       `yaml:"tmpfs"`
	Secrets     []string       `yaml:"secrets"`
	Labels      Labels         `yaml:"labels"`
	MemLimit    string         `yaml:"mem_limit"`
	CPUs        string         `yaml:"cpus"`
	// StopGracePeriod is how long a stop waits before it kills, as Compose
	// writes it (45s); empty is Docker's own default.
	StopGracePeriod string  `yaml:"stop_grace_period"`
	Logging         Logging `yaml:"logging"`
	// DependsOn is each service this one waits for, and its condition.
	DependsOn map[string]struct {
		Condition string `yaml:"condition"`
	} `yaml:"depends_on"`
}

// Logging is a service's log driver and its options.
type Logging struct {
	Driver  string            `yaml:"driver"`
	Options map[string]string `yaml:"options"`
}

// Network is what the tests read of a network.
type Network struct {
	Internal bool   `yaml:"internal"`
	External bool   `yaml:"external"`
	Name     string `yaml:"name"`
	IPAM     struct {
		Config []struct {
			Subnet string `yaml:"subnet"`
		} `yaml:"config"`
	} `yaml:"ipam"`
}

// File is a Compose file's services and networks.
type File struct {
	Services map[string]Service `yaml:"services"`
	Networks map[string]Network `yaml:"networks"`
}

// Load reads the Compose files at paths, each later one laid over the
// ones before as `docker compose -f a -f b` does (merge).
func Load(paths ...string) (File, error) {
	var merged *yaml.Node
	for _, path := range paths {
		data, err := os.ReadFile(path) //nolint:gosec // a file of the repository a test names
		if err != nil {
			return File{}, err
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return File{}, fmt.Errorf("%s: %w", path, err)
		}
		if len(doc.Content) != 1 {
			return File{}, fmt.Errorf("%s: not one YAML document", path)
		}
		if root := resolve(doc.Content[0]); merged == nil {
			merged = root
		} else {
			merged = merge(merged, root)
		}
	}
	var f File
	if merged == nil {
		return f, nil
	}
	if err := merged.Decode(&f); err != nil {
		return File{}, fmt.Errorf("%v: %w", paths, err)
	}
	return f, nil
}

// variable is a Compose interpolation: ${NAME}, ${NAME:-default},
// ${NAME-default}, or ${NAME:?message} and ${NAME?message}, which
// Compose refuses to start without.
var variable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-?])([^}]*))?\}`)

// Env is the service's environment as Compose hands it to the container
// with lookup's variables (Interpolate).
func (s Service) Env(lookup func(string) (string, bool)) map[string]string {
	out := make(map[string]string, len(s.Environment))
	for name, value := range s.Environment {
		v := ""
		if value != nil {
			v = fmt.Sprint(value)
		}
		out[name] = Interpolate(v, lookup)
	}
	return out
}

// Interpolate replaces the variables in text as Compose does with
// lookup's: ${NAME:-default} is the default when NAME is unset or empty,
// ${NAME-default} when it is unset, and every other form is NAME's value,
// empty when it is unset.
func Interpolate(text string, lookup func(string) (string, bool)) string {
	return variable.ReplaceAllStringFunc(text, func(m string) string {
		parts := variable.FindStringSubmatch(m)
		got, set := lookup(parts[1])
		switch {
		case parts[2] == ":-" && got == "", parts[2] == "-" && !set:
			return parts[3]
		}
		return got
	})
}

// Labels are a service's labels, given in either form Compose allows: a
// mapping or a list of name=value. The list form is the one whose names
// Compose interpolates.
type Labels map[string]string

// UnmarshalYAML reads both forms.
func (l *Labels) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.SequenceNode {
		return node.Decode((*map[string]string)(l))
	}
	var items []string
	if err := node.Decode(&items); err != nil {
		return err
	}
	*l = make(Labels, len(items))
	for _, item := range items {
		name, value, _ := strings.Cut(item, "=")
		(*l)[name] = value
	}
	return nil
}
