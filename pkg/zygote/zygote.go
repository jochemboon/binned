package zygote

import _ "embed"

// ELF is the tiny (~25 KB) statically linked Linux x86_64 Zygote PID 1 init binary
// embedded directly inside Binned so standby MicroVMs can be pre-booted and exec any
// webpage ELF over zero-copy ivshmem in milliseconds.
//
//go:embed zygote.elf
var ELF []byte
