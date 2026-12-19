/* Windows: a real OVERLAPPED read on a local byte-mode named pipe. */
#define _WIN32_WINNT 0x0601
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <stdio.h>
#include "frames.h"

/* Do not unwind past storage that an outstanding operation could reference. */
static void fail(const char *where, DWORD error) {
    fprintf(stderr, "%s: error %lu\n", where, (unsigned long)error);
    ExitProcess(1);
}
static HANDLE open_pair(HANDLE *writer) {
    char name[96];
    snprintf(name, sizeof name, "\\\\.\\pipe\\workshop-frames-%lu",
             (unsigned long)GetCurrentProcessId());
    HANDLE rd = CreateNamedPipeA(name, PIPE_ACCESS_INBOUND | FILE_FLAG_OVERLAPPED |
        FILE_FLAG_FIRST_PIPE_INSTANCE, PIPE_TYPE_BYTE | PIPE_READMODE_BYTE |
        PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS, 1, 4096, 4096, 0, NULL);
    if (rd == INVALID_HANDLE_VALUE) fail("CreateNamedPipe", GetLastError());

    /* Connect using an event before associating the pipe with the port. */
    OVERLAPPED conn = {0};
    conn.hEvent = CreateEvent(NULL, TRUE, FALSE, NULL);
    if (!conn.hEvent) fail("CreateEvent", GetLastError());
    BOOL ok = ConnectNamedPipe(rd, &conn);
    DWORD err = ok ? ERROR_SUCCESS : GetLastError();
    if (err != ERROR_IO_PENDING) fail("unexpected connect state", err);
    *writer = CreateFileA(name, GENERIC_WRITE, 0, NULL, OPEN_EXISTING, 0, NULL);
    if (*writer == INVALID_HANDLE_VALUE) fail("CreateFile", GetLastError());
    DWORD ignored;
    if (!GetOverlappedResult(rd, &conn, &ignored, TRUE)) fail("connect", GetLastError());
    CloseHandle(conn.hEvent);
    return rd;
}

int main(void) {
    HANDLE wr;
    HANDLE rd = open_pair(&wr);
    const ULONG_PTR stream_key = 1;
    HANDLE port = CreateIoCompletionPort(rd, NULL, stream_key, 1);
    if (!port) fail("CreateIoCompletionPort", GetLastError());
    Frames f = {0};
    for (;;) {
        OVERLAPPED op = {0};
        uint8_t buf[READ_SIZE];
        /* Exactly one outstanding read. Both op and buf stay live until dequeue. */
        BOOL ok = ReadFile(rd, buf, (DWORD)sizeof buf, NULL, &op);
        if (!ok) {
            DWORD err = GetLastError();
            if (err == ERROR_BROKEN_PIPE) break; /* Immediate failure: no packet. */
            if (err != ERROR_IO_PENDING) fail("ReadFile", err);
        }
        /* Start the local producer only after submitting the first read. */
        if (wr != INVALID_HANDLE_VALUE) {
            DWORD sent;
            if (!WriteFile(wr, sample, (DWORD)sizeof sample, &sent, NULL))
                fail("WriteFile", GetLastError());
            if (sent != sizeof sample) fail("short write", ERROR_WRITE_FAULT);
            CloseHandle(wr); wr = INVALID_HANDLE_VALUE;
        }
        DWORD bytes; ULONG_PTR key; OVERLAPPED *done = NULL;
        /* A synchronous success also queues a packet in the default mode. */
        ok = GetQueuedCompletionStatus(port, &bytes, &key, &done, INFINITE);
        DWORD err = ok ? ERROR_SUCCESS : GetLastError();
        if (!done || done != &op || key != stream_key) fail("completion identity", err);
        if (!ok) {
            if (err == ERROR_BROKEN_PIPE) break; /* Asynchronous end of stream. */
            fail("completed read", err);
        }
        if (!frames_feed(&f, buf, bytes, print_frame, NULL)) continue;
        fputs("invalid length\n", stderr); return 1;
    }
    CloseHandle(rd); CloseHandle(port);
    if (frames_eof(&f)) { fputs("truncated frame\n", stderr); return 1; }
    printf("frames=%u\n", f.count);
    return 0;
}
