BINARY := agora

.PHONY: fmt vet test build build-linux build-windows-desktop docker-up docker-down clean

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

build-windows-desktop:
	cd clients/windows-desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o ../../bin/AgoraDesktop.exe .

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down

clean:
	rm -rf bin
