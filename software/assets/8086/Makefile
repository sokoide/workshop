NASM ?= nasm
NDISASM ?= ndisasm
QEMU ?= qemu-system-i386
PYTHON ?= python3

.PHONY: all run inspect test test-strict clean

all: build/timing.img

build/timing.bin: timing.asm serial.inc
	@mkdir -p build
	$(NASM) -Werror -f bin -l build/timing.lst -o $@ $<

build/strict.bin: timing.asm serial.inc
	@mkdir -p build
	sed 's/jbe \.report/jb .report/' $< > build/strict.asm
	$(NASM) -Werror -f bin -o $@ build/strict.asm

build/%.img: build/%.bin
	@dd if=/dev/zero of=$@ bs=512 count=2880 2>/dev/null
	@dd if=$< of=$@ bs=512 conv=notrunc 2>/dev/null

run: build/timing.img
	$(QEMU) -accel tcg -machine pc -m 16M -display none -serial stdio -monitor none -nic none -boot a -drive file=$<,if=floppy,format=raw,readonly=on

inspect: build/timing.bin
	$(NDISASM) -b 16 -o 0x7c00 $<

test-strict: build/strict.img
test: build/timing.img
test test-strict:
	$(PYTHON) test_console.py "$(QEMU)" "$<"

clean:
	rm -rf build
