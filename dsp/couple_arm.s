#include "textflag.h"

// sumU8Block: sum n uint8 codes at p on ARMv7 NEON, 32 bytes per step.
// Caller guarantees n is a multiple of 32 and 32 <= n <= 1<<20 so the
// 32-bit lanes never overflow. R10 (g) and R11 (the linker's) are untouched.
TEXT ·sumU8Block(SB), NOSPLIT, $0-12
	MOVW p+0(FP), R0
	MOVW n+4(FP), R12
	WORD $0xf2804e50	// vmov.i8 q2, #0
step:
	WORD $0xf420020d	// vld1.8 {d0-d3}, [r0]!
	WORD $0xf3b002c0	// vpaddl.u8 q0, q0
	WORD $0xf3b006c2	// vpadal.u8 q0, q1
	WORD $0xf3b446c0	// vpadal.u16 q2, q0
	SUB.S $32, R12
	BGT step
	WORD $0xf2244b15	// vpadd.i32 d4, d4, d5
	WORD $0xf2244b14	// vpadd.i32 d4, d4, d4
	WORD $0xee142b10	// vmov.32 r2, d4[0]
	MOVW R2, ret+8(FP)
	RET

// shiftU8Block: saturating byte shift of n bytes from src to dst on ARMv7
// NEON, 32 bytes per step. Caller guarantees n is a multiple of 32, n >= 32,
// and shift is in [-254..-1] or [1..254]. R10 (g) and R11 (linker) untouched.
TEXT ·shiftU8Block(SB), NOSPLIT, $0-16
	MOVW dst+0(FP), R0
	MOVW src+4(FP), R1
	MOVW n+8(FP), R12
	MOVW shift+12(FP), R3
	CMP $0, R3
	BLT neg
	WORD $0xeee43b10	// vdup.8 q2, r3
pos:
	WORD $0xf421020d	// vld1.8 {d0-d3}, [r1]!
	WORD $0xf3000054	// vqadd.u8 q0, q0, q2
	WORD $0xf3022054	// vqadd.u8 q1, q1, q2
	WORD $0xf400020d	// vst1.8 {d0-d3}, [r0]!
	SUB.S $32, R12
	BGT pos
	RET
neg:
	RSB $0, R3, R3
	WORD $0xeee43b10	// vdup.8 q2, r3
negloop:
	WORD $0xf421020d	// vld1.8 {d0-d3}, [r1]!
	WORD $0xf3000254	// vqsub.u8 q0, q0, q2
	WORD $0xf3022254	// vqsub.u8 q1, q1, q2
	WORD $0xf400020d	// vst1.8 {d0-d3}, [r0]!
	SUB.S $32, R12
	BGT negloop
	RET
