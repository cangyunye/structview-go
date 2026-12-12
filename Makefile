BINARY ?= bin/sv
WEB_BINARY ?= bin/sv-web
VERSION ?= 0.4.0
LDFLAGS ?= -s -w -buildid= -X github.com/cangyunye/structview-go/cli.version=$(VERSION)
GO_BUILD = -trimpath -buildvcs=false -ldflags="$(LDFLAGS)"

.PHONY: build build-web test vet fmt cross upx size clean install install-web

build:
	CGO_ENABLED=0 go build $(GO_BUILD) -o $(BINARY) ./cmd/sv

# sv-web is built on its own: it brings in net/http, which sv must not carry.
build-web:
	CGO_ENABLED=0 go build $(GO_BUILD) -o $(WEB_BINARY) ./cmd/sv-web

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

cross:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(GO_BUILD) -o bin/sv-linux-amd64 ./cmd/sv
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(GO_BUILD) -o bin/sv-linux-arm64 ./cmd/sv
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(GO_BUILD) -o bin/sv-web-linux-amd64 ./cmd/sv-web
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(GO_BUILD) -o bin/sv-web-linux-arm64 ./cmd/sv-web

# Optional: compress the binary. UPX reduces ~6.0 MB to ~1.7 MB but adds
# startup decompression and may trigger security scanners; not used by default.
upx: build
	upx --best --lzma $(BINARY)

size: build
	ls -lh $(BINARY)

install: build
	install -m 0755 $(BINARY) /usr/local/bin/sv

install-web: build-web
	install -m 0755 $(WEB_BINARY) /usr/local/bin/sv-web

clean:
	rm -rf bin
