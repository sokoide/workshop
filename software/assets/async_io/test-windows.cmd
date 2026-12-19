@echo off
setlocal
rem Run from this directory in an MSVC Developer Command Prompt.
if not exist build mkdir build
pushd build || exit /b 1
cl /nologo /W4 /WX /std:c11 /TC ..\frames.c ..\test_frames.c /Fe:test_frames.exe || goto fail
test_frames.exe || goto fail
cl /nologo /W4 /WX /std:c11 /TC ..\frames.c ..\iocp.c /Fe:iocp.exe || goto fail
iocp.exe > actual.txt || goto fail
fc /L ..\expected.txt actual.txt || goto fail
type actual.txt
popd
exit /b 0
:fail
popd
exit /b 1
