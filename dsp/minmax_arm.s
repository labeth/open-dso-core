#include "textflag.h"

// minMax8Block: 32 codes a step into two running minima and maxima on NEON
// (each WORD's instruction beside it), folded pairwise at the end. R10 (g)
// and R11 (the linker's) are untouched.
TEXT ·minMax8Block(SB), NOSPLIT, $0-10
	MOVW p+0(FP), R0
	MOVW n+4(FP), R12
	WORD $0xf3c70e5f	// vmov.i8 q8, #255
	WORD $0xf3c72e5f	// vmov.i8 q9, #255
	WORD $0xf2c04e50	// vmov.i8 q10, #0
	WORD $0xf2c06e50	// vmov.i8 q11, #0
step:
	WORD $0xf420020d	// vld1.8 {d0-d3}, [r0]!
	WORD $0xf34006d0	// vmin.u8 q8, q8, q0
	WORD $0xf34226d2	// vmin.u8 q9, q9, q1
	WORD $0xf34446c0	// vmax.u8 q10, q10, q0
	WORD $0xf34666c2	// vmax.u8 q11, q11, q1
	SUB.S $32, R12
	BGT step
	WORD $0xf34006f2	// vmin.u8 q8, q8, q9
	WORD $0xf34446e6	// vmax.u8 q10, q10, q11
	WORD $0xf3400ab1	// vpmin.u8 d16, d16, d17
	WORD $0xf3400ab0	// vpmin.u8 d16, d16, d16
	WORD $0xf3400ab0	// vpmin.u8 d16, d16, d16
	WORD $0xf3400ab0	// vpmin.u8 d16, d16, d16
	WORD $0xf3444aa5	// vpmax.u8 d20, d20, d21
	WORD $0xf3444aa4	// vpmax.u8 d20, d20, d20
	WORD $0xf3444aa4	// vpmax.u8 d20, d20, d20
	WORD $0xf3444aa4	// vpmax.u8 d20, d20, d20
	WORD $0xeed02b90	// vmov.u8 r2, d16[0]
	WORD $0xeed43b90	// vmov.u8 r3, d20[0]
	MOVB R2, lo+8(FP)
	MOVB R3, hi+9(FP)
	RET

// minMax8Spans: per-column inclusive min/max over uint8 samples on ARMv7
// NEON. Uses overlapping end vector loads and VST1.8 lane stores so no
// NEON->ARM VMOV stall occurs for runs >= 16 samples. R10 (g) and R11
// (linker) are untouched.
TEXT ·minMax8Spans(SB), NOSPLIT, $0-24
	MOVW s+0(FP), R0
	MOVW lo+4(FP), R1
	MOVW hi+8(FP), R2
	MOVW mn+12(FP), R3
	MOVW mx+16(FP), R4
	MOVW n+20(FP), R5
	CMP $0, R5
	BLE done8
col8:
	MOVW.P 4(R1), R6	// a = *lo++
	MOVW.P 4(R2), R7	// b = *hi++
	SUB R6, R7, R8
	ADD $1, R8		// count = b - a + 1 (>= 1)
	ADD R6, R0, R9		// ptr = &s[a]
	CMP $32, R8
	BGE vec32
	CMP $16, R8
	BGE vec16_8
	// Scalar path for 1..15 samples.
	MOVBU.P 1(R9), R6	// loV = *ptr++
	MOVW R6, R7		// hiV = loV
	SUB.S $1, R8
	BEQ scalar8_store
scalar8_loop:
	MOVBU.P 1(R9), R12
	CMP R6, R12
	MOVW.LO R12, R6
	CMP R7, R12
	MOVW.HI R12, R7
	SUB.S $1, R8
	BNE scalar8_loop
scalar8_store:
	MOVB.P R6, 1(R3)
	MOVB.P R7, 1(R4)
	SUB.S $1, R5
	BNE col8
	RET

vec16_8:
	// 16..31 samples: load first 16 and overlapping last 16.
	SUB $16, R8, R7
	ADD R7, R9, R7		// end16 = ptr + (count - 16)
	WORD $0xf4290a0f	// vld1.8 {d0-d1}, [r9]
	WORD $0xf4272a0f	// vld1.8 {d2-d3}, [r7]
	WORD $0xf3400652	// vmin.u8 q8, q0, q1
	WORD $0xf3404642	// vmax.u8 q10, q0, q1
	B fold8

vec32:
	// >= 32 samples: 32 uint8s per step plus overlapping final 32 if needed.
	ADD R8, R9, R7
	SUB $32, R7		// end32 = ptr + count - 32
	WORD $0xf469020d	// vld1.8 {d16-d19}, [r9]!
	WORD $0xf26041f0	// vmov q10, q8
	WORD $0xf26261f2	// vmov q11, q9
	SUB.S $32, R8
	BEQ merge32
loop32:
	CMP $32, R8
	BLT last32
	WORD $0xf429020d	// vld1.8 {d0-d3}, [r9]!
	WORD $0xf34006d0	// vmin.u8 q8, q8, q0
	WORD $0xf34226d2	// vmin.u8 q9, q9, q1
	WORD $0xf34446c0	// vmax.u8 q10, q10, q0
	WORD $0xf34666c2	// vmax.u8 q11, q11, q1
	SUB.S $32, R8
	BNE loop32
	B merge32
last32:
	WORD $0xf427020f	// vld1.8 {d0-d3}, [r7]
	WORD $0xf34006d0	// vmin.u8 q8, q8, q0
	WORD $0xf34226d2	// vmin.u8 q9, q9, q1
	WORD $0xf34446c0	// vmax.u8 q10, q10, q0
	WORD $0xf34666c2	// vmax.u8 q11, q11, q1
merge32:
	WORD $0xf34006f2	// vmin.u8 q8, q8, q9
	WORD $0xf34446e6	// vmax.u8 q10, q10, q11
fold8:
	WORD $0xf3400ab1	// vpmin.u8 d16, d16, d17
	WORD $0xf3400ab0	// vpmin.u8 d16, d16, d16
	WORD $0xf3400ab0	// vpmin.u8 d16, d16, d16
	WORD $0xf3400ab0	// vpmin.u8 d16, d16, d16
	WORD $0xf3444aa5	// vpmax.u8 d20, d20, d21
	WORD $0xf3444aa4	// vpmax.u8 d20, d20, d20
	WORD $0xf3444aa4	// vpmax.u8 d20, d20, d20
	WORD $0xf3444aa4	// vpmax.u8 d20, d20, d20
	WORD $0xf4c3000d	// vst1.8 {d16[0]}, [r3]!
	WORD $0xf4c4400d	// vst1.8 {d20[0]}, [r4]!
	SUB.S $1, R5
	BNE col8
done8:
	RET
