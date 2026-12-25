CC ?= cc
CFLAGS ?= -O2
WARNINGS := -std=c11 -Wall -Wextra -Wpedantic -Werror
SOURCE := frame_contract.c test_frame.c
HEADERS := frame_contract.h

.PHONY: all test test-strict sanitize inspect clean
all: test
build:
	@mkdir -p $@

build/test: $(SOURCE) $(HEADERS) | build
	$(CC) $(WARNINGS) $(CFLAGS) $(SOURCE) -o $@

build/strict: $(SOURCE) $(HEADERS) | build
	$(CC) $(WARNINGS) $(CFLAGS) -DSTRICT_READER $(SOURCE) -o $@

build/sanitized: $(SOURCE) $(HEADERS) | build
	$(CC) $(WARNINGS) -g -O1 -fsanitize=address,undefined -fno-sanitize-recover=all -fno-omit-frame-pointer $(SOURCE) -o $@

build/frame_contract.o: frame_contract.c $(HEADERS) | build
	$(CC) $(WARNINGS) $(CFLAGS) -c frame_contract.c -o $@

test: build/test
	./build/test

# Intentionally fails with the original source. See the workshop.
test-strict: build/strict
	./build/strict

sanitize: build/sanitized
	./build/sanitized

inspect: build/frame_contract.o
	file build/frame_contract.o
	nm build/frame_contract.o

clean:
	rm -f build/test build/strict build/sanitized build/frame_contract.o
	rm -rf build/sanitized.dSYM
	@rmdir build 2>/dev/null || true
