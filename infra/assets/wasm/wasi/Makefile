.PHONY: all test clean
all: build/duration.wasm
build/duration.wasm: main.go go.mod
	@mkdir -p build
	GOOS=wasip1 GOARCH=wasm go build -trimpath -o $@ .
test: all
	node test.mjs
clean:
	$(RM) build/duration.wasm build/timings/last.txt
