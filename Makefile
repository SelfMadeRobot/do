VERSION ?= 0.1.0
LDFLAGS := -s -w -X github.com/SelfMadeRobot/dothing/cmd.Version=$(VERSION)
DIST    := dist

.PHONY: build test vet release clean

build:
	go build -ldflags '$(LDFLAGS)' -o dothing .

test:
	go test ./...

vet:
	go vet ./...

# Cross-compile the binaries you ship to clients.
release: clean
	GOOS=linux   GOARCH=amd64 go build -ldflags '$(LDFLAGS)' -o $(DIST)/dothing-linux-amd64 .
	GOOS=darwin  GOARCH=amd64 go build -ldflags '$(LDFLAGS)' -o $(DIST)/dothing-darwin-amd64 .
	GOOS=darwin  GOARCH=arm64 go build -ldflags '$(LDFLAGS)' -o $(DIST)/dothing-darwin-arm64 .
	GOOS=windows GOARCH=amd64 go build -ldflags '$(LDFLAGS)' -o $(DIST)/dothing-windows-amd64.exe .

clean:
	rm -rf $(DIST) dothing
