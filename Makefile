DIST_DIR := dist
LDFLAGS  := -s -w

.PHONY: all run tidy test build-windows build-linux clean

all: build-windows build-linux

tidy:
	go mod tidy

test:
	go test ./...

run:
	go run .

build-windows:
	@mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="$(LDFLAGS) -H=windowsgui" -o $(DIST_DIR)/lancast.exe .
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o $(DIST_DIR)/lancast-agent.exe ./cmd/agent
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="$(LDFLAGS) -H=windowsgui" -o $(DIST_DIR)/lancast-agent-bg.exe ./cmd/agent
	@echo "Built Windows binaries in $(DIST_DIR)/"

build-linux:
	@mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o $(DIST_DIR)/lancast .
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o $(DIST_DIR)/lancast-agent ./cmd/agent
	@echo "Built Linux binaries in $(DIST_DIR)/"

clean:
	rm -rf $(DIST_DIR)
