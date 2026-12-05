// Package jsonfile edits hand-written JSON without shuffling it.
package jsonfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// object is a JSON object that keeps its key order, so editing a hand-written
// file does not shuffle it. Values are held as written.
type Object struct {
	Keys   []string
	Values map[string]json.RawMessage
}

func New() *Object { return &Object{Values: map[string]json.RawMessage{}} }

// parseObject rejects repeated keys, because rewriting the file would silently
// drop one of them.
func Parse(raw []byte) (*Object, error) {
	if !json.Valid(raw) {
		return nil, errors.New("invalid JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("expected a JSON object")
	}
	o := New()
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if _, dup := o.Values[key]; dup {
			return nil, fmt.Errorf("%q is defined twice; fix that first", key)
		}
		o.Set(key, v)
	}
	return o, nil
}

func (o *Object) Set(key string, v json.RawMessage) {
	if _, ok := o.Values[key]; !ok {
		o.Keys = append(o.Keys, key)
	}
	o.Values[key] = v
}

// put encodes a Go value into the object.
func (o *Object) Put(key string, v any) error {
	raw, err := Marshal(v)
	if err != nil {
		return err
	}
	o.Set(key, raw)
	return nil
}

// child returns a nested object, empty if the key is absent.
func (o *Object) Child(key string) (*Object, error) {
	raw, ok := o.Values[key]
	if !ok {
		return New(), nil
	}
	c, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	return c, nil
}

func (o *Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.Keys {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := Marshal(k)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(o.Values[k])
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func Marshal(v any) ([]byte, error) {
	if o, ok := v.(*Object); ok {
		return o.MarshalJSON()
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// format renders the file, keeping the indentation of the previous version.
func (o *Object) Format(previous []byte) ([]byte, error) {
	indent := "  "
	for _, line := range strings.Split(string(previous), "\n") {
		if t := strings.TrimLeft(line, " \t"); t != "" && t != line {
			indent = line[:len(line)-len(t)]
			break
		}
	}
	raw, err := o.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := json.Indent(&b, raw, "", indent); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// Delete removes key, if present.
func (o *Object) Delete(key string) {
	if _, ok := o.Values[key]; !ok {
		return
	}
	delete(o.Values, key)
	o.Keys = slices.DeleteFunc(o.Keys, func(k string) bool { return k == key })
}
