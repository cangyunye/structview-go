BINARY ?= bin/sv
VERSION ?= 0.2.0
LDFLAGS ?= -s -w -buildid= -X github.com/cangyunye/structview-go/cli.version=$(VERSION)
GO_BUILD = -trimpath -buildvcs=false -ldflags="$(LDFLAGS)"

.PHONY: build test vet fmt cross upx size clean install

build:
	CGO_ENABLED=0 go build $(GO_BUILD) -o $(BINARY) ./cmd/sv

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

cross:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(GO_BUILD) -o bin/sv-linux-amd64 ./cmd/sv
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(GO_BUILD) -o bin/sv-linux-arm64 ./cmd/sv

# Optional: compress the binary. UPX reduces ~6.0 MB to ~1.7 MB but adds
# startup decompression and may trigger security scanners; not used by default.
upx: build
	upx --best --lzma $(BINARY)

size: build
	ls -lh $(BINARY)

install: build
	install -m 0755 $(BINARY) /usr/local/bin/sv

clean:
	rm -rf bin
