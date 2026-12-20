# Optional pinned tools are confined to the ignored build directory.
WABT_VERSION := 1.0.39
TOOLBIN := $(CURDIR)/build/tools/node_modules/.bin
WAT2WASM ?= $(if $(wildcard $(TOOLBIN)/wat2wasm),$(TOOLBIN)/wat2wasm,wat2wasm)
WASM2WAT ?= $(if $(wildcard $(TOOLBIN)/wasm2wat),$(TOOLBIN)/wasm2wat,wasm2wat)
NODE ?= node

.PHONY: build tools inspect test clean

build: build/duration.wasm build/pipeline.wasm

tools:
	npm install --prefix ./build/tools --ignore-scripts --no-save --no-package-lock --no-audit --no-fund wabt@$(WABT_VERSION)

build/%.wasm: %.wat
	@mkdir -p build
	"$(WAT2WASM)" $< -o $@

inspect: build/duration.wasm
	"$(WASM2WAT)" $<

test: build
	$(NODE) observe.mjs
	@command -v "$(WAT2WASM)" >/dev/null || exit 1; \
	if "$(WAT2WASM)" bad-stack.wat -o build/bad-stack.wasm >build/bad-stack.log 2>&1; then \
	  echo "ERROR: type-invalid module compiled"; exit 1; \
	elif grep -qi 'type mismatch' build/bad-stack.log; then \
	  echo "bad-stack.wat: rejected (type mismatch)"; \
	else cat build/bad-stack.log; exit 1; fi

clean:
	rm -rf ./build
