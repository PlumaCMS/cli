// Package spec holds the Pluma CMS schemas. The files are generated copies of the
// specification project's schemas; run `make schemas` to refresh them.
package spec

import (
	"bytes"
	"embed"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed all:schemas
var files embed.FS

// Version is the specification version this tool implements.
const Version = "0.1"

const base = "https://pluma.invalid/"

// Schemas are the compiled documents a site is validated against.
type Schemas struct {
	Site, Index, Engine *jsonschema.Schema
}

// Load compiles the embedded schemas.
func Load() (*Schemas, error) {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for _, name := range []string{"site", "page", "index", "engine"} {
		file := name + ".schema.json"
		raw, err := files.ReadFile("schemas/" + file)
		if err != nil {
			return nil, fmt.Errorf("schema %s missing, build with `make build`: %w", file, err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("schema %s: %w", file, err)
		}
		if err := c.AddResource(base+file, doc); err != nil {
			return nil, err
		}
	}
	site, err := c.Compile(base + "site.schema.json")
	if err != nil {
		return nil, err
	}
	index, err := c.Compile(base + "index.schema.json")
	if err != nil {
		return nil, err
	}
	engine, err := c.Compile(base + "engine.schema.json")
	if err != nil {
		return nil, err
	}
	return &Schemas{Site: site, Index: index, Engine: engine}, nil
}
