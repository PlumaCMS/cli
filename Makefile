SPEC ?= ../LWCMS

.PHONY: schemas build test check

schemas:
	mkdir -p internal/spec/schemas
	rm -f internal/spec/schemas/*.json
	cp $(SPEC)/schemas/*.schema.json internal/spec/schemas/

build: schemas
	go build -o lw ./cmd/lw

test: schemas
	LW_SPEC=$(abspath $(SPEC)) go test ./...

check: build
	./lw validate $(SPEC)/examples/basic
