#include "textflag.h"

// fill16 writes v into n consecutive uint16 pixels at dst using NEON
// write-only stores (64 bytes = 32 pixels = one Cortex-A8 L1D cache line per
// main loop step), eliminating the read+write traffic of row-to-row memmove.
// R10 (g) and R11 (linker) are untouched.
TEXT ·fill16(SB), NOSPLIT, $0-10
	MOVW dst+0(FP), R0
	MOVW n+4(FP), R12
	MOVHU v+8(FP), R2
	CMP $16, R12
	BLT tail
	WORD $0xeea02b30	// vdup.16 q0, r2
	WORD $0xeea22b30	// vdup.16 q1, r2
	CMP $32, R12
	BLT one16
loop32:
	WORD $0xf400024d	// vst1.16 {d0-d3}, [r0]!
	WORD $0xf400024d	// vst1.16 {d0-d3}, [r0]!
	SUB $32, R12
	CMP $32, R12
	BGE loop32
one16:
	CMP $16, R12
	BLT tail
	WORD $0xf400024d	// vst1.16 {d0-d3}, [r0]!
	SUB $16, R12
tail:
	CMP $0, R12
	BLE done
loop1:
	MOVH.P R2, 2(R0)
	SUB.S $1, R12
	BNE loop1
done:
	RET
