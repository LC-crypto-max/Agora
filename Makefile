BINARY := agora

.PHONY: fmt vet test build build-linux clean

fmt:
	gofmt -s -w .

vet:
	go vet ./...

test:
	go test -race -v -count=1 ./...

build:
	go build -trimpath -o bin/$(BINARY) .

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/$(BINARY)-linux-amd64 .

clean:
	rm -rf bin
