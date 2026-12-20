COM1 equ 0x3f8

; Initialize the emulated 16550 COM1 port to 115200 baud, 8N1, FIFO disabled.
serial_init:
    mov dx, COM1 + 1
    xor al, al
    out dx, al               ; Disable UART interrupts; use polling instead.
    mov dx, COM1 + 3
    mov al, 0x80
    out dx, al               ; Divisor Latch Access Bit (DLAB).
    mov dx, COM1
    mov al, 1
    out dx, al               ; Divisor low byte.
    inc dx
    xor al, al
    out dx, al               ; Divisor high byte.
    mov dx, COM1 + 3
    mov al, 3
    out dx, al               ; Reset DLAB, select 8 data bits, no parity, 1 stop.
    dec dx
    xor al, al
    out dx, al               ; Disable FIFO.
    ret

; Print a NUL-terminated string from DS:SI. Advances SI and clobbers AL.
print_string:
    lodsb
    test al, al
    jz .done
    call serial_putc
    jmp print_string
.done:
    ret

; Send AL and preserve AX and DX while polling COM1.
serial_putc:
    push dx
    push ax
    mov dx, COM1 + 5
.wait:
    in al, dx
    test al, 0x20            ; Transmitter Holding Register Empty.
    jz .wait
    mov dx, COM1
    pop ax
    out dx, al
    pop dx
    ret
