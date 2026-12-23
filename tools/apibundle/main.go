// Command apibundle merges the per-domain OpenAPI source files in api/src into the
// single published contract api/openapi.yaml and validates the result.
//
//	go run ./tools/apibundle            # write api/openapi.yaml
//	go run ./tools/apibundle -check     # fail if api/openapi.yaml is out of date (CI)
//
// Source files are plain OpenAPI fragments. _root.yaml carries openapi/info/servers and
// the shared components; every other file contributes tags, paths and components.
// All $refs use the bundled form (#/components/...), so no rewriting is needed.
// A path or component defined in two files is an error.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

const header = "# GENERATED FILE - do not edit.\n# Edit the fragments in api/src/ and run `make api` (go run ./tools/apibundle).\n"

func main() {
	srcDir := flag.String("src", "api/src", "directory of OpenAPI source fragments")
	outPath := flag.String("out", "api/openapi.yaml", "bundled contract to write")
	check := flag.Bool("check", false, "verify the bundled contract is up to date instead of writing it")
	flag.Parse()

	out, err := bundle(*srcDir)
	if err != nil {
		fatal(err)
	}
	if err := validate(out); err != nil {
		fatal(fmt.Errorf("bundled contract is not valid OpenAPI: %w", err))
	}
	if *check {
		existing, err := os.ReadFile(*outPath)
		if err != nil {
			fatal(err)
		}
		if !bytes.Equal(existing, out) {
			fatal(fmt.Errorf("%s is out of date: run `make api`", *outPath))
		}
		fmt.Println("api contract is up to date")
		return
	}
	// Write to a sibling file and rename it into place, so that a test run that reads
	// the contract while it is being regenerated never sees half a document.
	tmp, err := os.CreateTemp(filepath.Dir(*outPath), ".openapi-*.yaml")
	if err != nil {
		fatal(err)
	}
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		fatal(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		fatal(err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		fatal(err)
	}
	if err := os.Rename(tmp.Name(), *outPath); err != nil {
		os.Remove(tmp.Name())
		fatal(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", *outPath, len(out))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "apibundle:", err)
	os.Exit(1)
}

func bundle(srcDir string) ([]byte, error) {
	files, err := filepath.Glob(filepath.Join(srcDir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no fragments found in %s", srcDir)
	}
	sort.Strings(files)

	root := map[string]any{}
	paths := map[string]any{}
	components := map[string]map[string]any{}
	var tags []any
	seenTag := map[string]string{}
	origin := map[string]string{}

	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for key, value := range doc {
			switch key {
			case "paths":
				m, ok := value.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("%s: paths must be a mapping", file)
				}
				for p, item := range m {
					if prev, dup := origin["path "+p]; dup {
						return nil, fmt.Errorf("path %s is defined in both %s and %s", p, prev, file)
					}
					origin["path "+p] = file
					paths[p] = item
				}
			case "components":
				m, ok := value.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("%s: components must be a mapping", file)
				}
				for section, entries := range m {
					em, ok := entries.(map[string]any)
					if !ok {
						return nil, fmt.Errorf("%s: components.%s must be a mapping", file, section)
					}
					if components[section] == nil {
						components[section] = map[string]any{}
					}
					for name, def := range em {
						id := "component " + section + "/" + name
						if prev, dup := origin[id]; dup {
							return nil, fmt.Errorf("components.%s.%s is defined in both %s and %s", section, name, prev, file)
						}
						origin[id] = file
						components[section][name] = def
					}
				}
			case "tags":
				list, ok := value.([]any)
				if !ok {
					return nil, fmt.Errorf("%s: tags must be a list", file)
				}
				for _, t := range list {
					tm, _ := t.(map[string]any)
					name, _ := tm["name"].(string)
					if name == "" {
						return nil, fmt.Errorf("%s: every tag needs a name", file)
					}
					if prev, dup := seenTag[name]; dup {
						return nil, fmt.Errorf("tag %s is defined in both %s and %s", name, prev, file)
					}
					seenTag[name] = file
					tags = append(tags, t)
				}
			default:
				if _, dup := root[key]; dup {
					return nil, fmt.Errorf("top-level key %q is defined more than once (second in %s)", key, file)
				}
				root[key] = value
			}
		}
	}

	doc := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, value any) error {
		if value == nil {
			return nil
		}
		k := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
		v := &yaml.Node{}
		if err := v.Encode(value); err != nil {
			return err
		}
		doc.Content = append(doc.Content, k, v)
		return nil
	}
	for _, key := range []string{"openapi", "info", "servers", "security"} {
		if err := add(key, root[key]); err != nil {
			return nil, err
		}
		delete(root, key)
	}
	if len(root) > 0 {
		extra := make([]string, 0, len(root))
		for k := range root {
			extra = append(extra, k)
		}
		sort.Strings(extra)
		return nil, fmt.Errorf("unsupported top-level keys in fragments: %v", extra)
	}
	if len(tags) > 0 {
		if err := add("tags", tags); err != nil {
			return nil, err
		}
	}
	if err := add("paths", paths); err != nil {
		return nil, err
	}
	comp := map[string]any{}
	for section, entries := range components {
		comp[section] = entries
	}
	if err := add("components", comp); err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func validate(data []byte) error {
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(data)
	if err != nil {
		return err
	}
	return doc.Validate(context.Background())
}
