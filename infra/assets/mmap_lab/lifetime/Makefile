CC ?= cc
CFLAGS ?= -O2 -g
WARNINGS = -Wall -Wextra -Wpedantic
BIN = build/lifetime

.PHONY: all test clean

all: $(BIN)

$(BIN): lifetime.c
	mkdir -p build
	$(CC) $(CPPFLAGS) $(CFLAGS) $(WARNINGS) -std=c11 $(LDFLAGS) -o $@ $< $(LDLIBS)

test: $(BIN)
	$(BIN) read
	$(BIN) private
	$(BIN) shared
	$(BIN) shared --fsync

clean:
	rm -f $(BIN)
