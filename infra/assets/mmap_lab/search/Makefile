CFLAGS ?= -O2 -g
BIN = build/mmap_index

.PHONY: all check clean
all: $(BIN)

$(BIN): mmap_index.c Makefile
	mkdir -p build
	$(CC) $(CPPFLAGS) $(CFLAGS) -std=c11 -Wall -Wextra -Wpedantic $(LDFLAGS) -o $@ mmap_index.c $(LDLIBS)

check: $(BIN)
	sh check.sh ./$(BIN)

clean:
	rm -f $(BIN)
