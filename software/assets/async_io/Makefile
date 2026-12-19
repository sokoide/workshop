CC ?= cc
CFLAGS ?= -std=c11 -O2 -Wall -Wextra -Werror -pedantic
BUILD_DIR ?= build

.PHONY: test run trace
test: $(BUILD_DIR)/test_frames $(BUILD_DIR)/ready
	$(BUILD_DIR)/test_frames
	$(BUILD_DIR)/ready --trace >$(BUILD_DIR)/actual.txt 2>$(BUILD_DIR)/trace.txt
	diff -u expected.txt $(BUILD_DIR)/actual.txt
	grep -Fxq 'EAGAIN: want=3 have=1' $(BUILD_DIR)/trace.txt
	grep -Fxq 'EOF: frames=3' $(BUILD_DIR)/trace.txt

trace: $(BUILD_DIR)/ready
	$(BUILD_DIR)/ready --trace >/dev/null

run: $(BUILD_DIR)/ready
	$(BUILD_DIR)/ready

$(BUILD_DIR):
	mkdir -p $@

$(BUILD_DIR)/ready: ready.c frames.c frames.h | $(BUILD_DIR)
	$(CC) $(CFLAGS) ready.c frames.c -o $@

$(BUILD_DIR)/test_frames: test_frames.c frames.c frames.h | $(BUILD_DIR)
	$(CC) $(CFLAGS) test_frames.c frames.c -o $@
