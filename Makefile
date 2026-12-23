SPEC ?= ../PlumaSpec

.PHONY: schemas build install test check

schemas:
	mkdir -p internal/spec/schemas
	rm -f internal/spec/schemas/*.json
	cp $(SPEC)/schemas/*.schema.json internal/spec/schemas/
	rm -rf internal/scaffold/starter
	mkdir -p internal/scaffold/starter/theme internal/scaffold/starter/js
	cp $(SPEC)/examples/basic/public/assets/js/custom.js internal/scaffold/starter/js/
	cp $(SPEC)/examples/basic/public/assets/favicon.svg internal/scaffold/starter/
	cp $(SPEC)/examples/basic/public/assets/theme/*.css $(SPEC)/examples/basic/public/assets/theme/*.js internal/scaffold/starter/theme/
	sh internal/theme/history.sh $(SPEC) > internal/theme/history.txt

build: schemas
	go build -o pluma ./cmd/pluma

test: schemas
	PLUMA_SPEC=$(abspath $(SPEC)) go test ./...

install: schemas
	go install ./cmd/pluma

check: build
	PLUMA_SITE_URL=https://example.com/ ./pluma validate $(SPEC)/examples/basic
