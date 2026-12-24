.PHONY: build test vet clean serve

build:
	go build -trimpath -ldflags "-X main.version=$${VERSION:-development}" -o compretz ./cmd/compretz

test:
	go test ./...

vet:
	go vet ./...

serve:
	go run ./cmd/compretz serve -a 127.0.0.1:8080

clean:
	rm -f compretz
