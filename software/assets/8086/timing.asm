; A one-sector CI timing console. NASM flat binary, original 8086 instructions.
cpu 8086
bits 16
org 0x7c00

COM1 equ 0x3f8
BUDGET_SECONDS equ 10

    jmp 0x0000:entry          ; Normalize either BIOS entry segment to CS=0.
entry:
    cli
    xor ax, ax
    mov ds, ax
    mov ss, ax
    mov sp, 0x7c00            ; First CALL pushes below the loaded sector.
    cld                      ; LODSB increments SI.
    call serial_init

    mov si, banner
    call print_string
next_run:
    mov si, build_prompt
    call print_string
    call read_digit          ; AL = numeric value, not ASCII.
    mov bl, al

    mov si, test_prompt
    call print_string
    call read_digit
    add bl, al               ; Two digits: total is 0–18 seconds.

    mov si, total_prefix
    call print_string
    mov al, bl
    call print_total
    mov si, within_budget
    cmp bl, BUDGET_SECONDS   ; Unsigned comparison of nonnegative durations.
    jbe .report              ; Equality counts as within budget.
    mov si, over_budget
.report:
    call print_string
    jmp next_run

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

; Accept and echo a single ASCII digit. Ignore everything else.
; Returns numeric 0..9 in AL; does not modify BL.
read_digit:
    mov dx, COM1 + 5         ; Line Status Register.
.wait:
    in al, dx
    test al, 1               ; Data Ready.
    jz .wait
    mov dx, COM1
    in al, dx
    cmp al, '0'
    jb read_digit
    cmp al, '9'
    ja read_digit
    call serial_putc
    sub al, '0'
    push ax
    mov si, crlf
    call print_string
    pop ax
    ret

; Print AL=0..18 in decimal. BL is preserved.
print_total:
    xor ah, ah
    mov dl, 10
    div dl                   ; AX / DL gives quotient AL, remainder AH.
    test al, al
    jz .ones                 ; Do not print a leading zero.
    add al, '0'
    call serial_putc
.ones:
    mov al, ah
    add al, '0'
    call serial_putc         ; Output the ones digit.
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

banner        db 'CI timing console (10 s budget)', 13, 10, 0
build_prompt  db 'Build seconds [0-9]: ', 0
test_prompt   db 'Test seconds [0-9]: ', 0
total_prefix  db 'Total: ', 0
within_budget db ' s - within budget', 13, 10, 0
over_budget   db ' s - over budget', 13, 10, 0
crlf          db 13, 10, 0

times 510-($-$$) db 0
dw 0xaa55
