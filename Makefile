.PHONY: build test clean run

build:
	go build -o mcp-mysql-server .

test:
	go test ./...

clean:
	rm -f mcp-mysql-server

run: build
	./mcp-mysql-server

