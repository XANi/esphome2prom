# generate version number
version=$(shell git describe --tags --long --always --dirty|sed 's/^v//')
binfile=esphome2prom

.FORCE:

all:
	go build -ldflags "-X main.version=$(version)" $(binfile).go
	-@go fmt

static: .FORCE
	CGO_ENABLED=0 go build -ldflags "-X main.version=$(version) -extldflags \"-static\"" -o $(binfile).static $(binfile).go

.PHONY: amd64 arm arm64 release

amd64:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=$(version) -extldflags \"-static\"" -o $(binfile).amd64 $(binfile).go
arm:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm go build  -ldflags "-X main.version=$(version) -extldflags \"-static\"" -o $(binfile).arm $(binfile).go
arm64:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build  -ldflags "-X main.version=$(version) -extldflags \"-static\"" -o $(binfile).arm64 $(binfile).go

release: amd64 arm arm64
version:
	@echo $(version)
