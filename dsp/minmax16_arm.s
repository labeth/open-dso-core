#include "textflag.h"

// minMax16Spans: per-column inclusive min/max over uint16 samples on ARMv7
// NEON. Uses overlapping end vector loads and VST1.16 lane stores so no
// NEON->ARM VMOV stall occurs for runs >= 8 samples. R10 (g) and R11 (linker)
// are untouched.
TEXT ·minMax16Spans(SB), NOSPLIT, $0-24
	MOVW s+0(FP), R0
	MOVW lo+4(FP), R1
	MOVW hi+8(FP), R2
	MOVW mn+12(FP), R3
	MOVW mx+16(FP), R4
	MOVW n+20(FP), R5
	CMP $0, R5
	BLE done
col:
	MOVW.P 4(R1), R6	// a = *lo++
	MOVW.P 4(R2), R7	// b = *hi++
	SUB R6, R7, R8
	ADD $1, R8		// count = b - a + 1 (>= 1)
	ADD R6<<1, R0, R9	// ptr = &s[a]
	CMP $16, R8
	BGE vec16
	CMP $8, R8
	BGE vec8
	// Scalar path for 1..7 samples.
	MOVHU.P 2(R9), R6	// loV = *ptr++
	MOVW R6, R7		// hiV = loV
	SUB.S $1, R8
	BEQ scalar_store
scalar_loop:
	MOVHU.P 2(R9), R12
	CMP R6, R12
	MOVW.LO R12, R6
	CMP R7, R12
	MOVW.HI R12, R7
	SUB.S $1, R8
	BNE scalar_loop
scalar_store:
	MOVH.P R6, 2(R3)
	MOVH.P R7, 2(R4)
	SUB.S $1, R5
	BNE col
	RET

vec8:
	// 8..15 samples: load first 8 and overlapping last 8.
	SUB $8, R8, R7
	ADD R7<<1, R9, R7	// end8 = ptr + 2*(count-8)
	WORD $0xf4290a4f	// vld1.16 {d0-d1}, [r9]
	WORD $0xf4272a4f	// vld1.16 {d2-d3}, [r7]
	WORD $0xf3500652	// vmin.u16 q8, q0, q1
	WORD $0xf3504642	// vmax.u16 q10, q0, q1
	B fold16

vec16:
	// >= 16 samples: 16 uint16s per step plus overlapping final 16 if needed.
	ADD R8<<1, R9, R7
	SUB $32, R7		// end16 = ptr + 2*count - 32
	WORD $0xf469024d	// vld1.16 {d16-d19}, [r9]!
	WORD $0xf26041f0	// vmov q10, q8
	WORD $0xf26261f2	// vmov q11, q9
	SUB.S $16, R8
	BEQ merge16
loop16:
	CMP $16, R8
	BLT last16
	WORD $0xf429024d	// vld1.16 {d0-d3}, [r9]!
	WORD $0xf35006d0	// vmin.u16 q8, q8, q0
	WORD $0xf35226d2	// vmin.u16 q9, q9, q1
	WORD $0xf35446c0	// vmax.u16 q10, q10, q0
	WORD $0xf35666c2	// vmax.u16 q11, q11, q1
	SUB.S $16, R8
	BNE loop16
	B merge16
last16:
	WORD $0xf427024f	// vld1.16 {d0-d3}, [r7]
	WORD $0xf35006d0	// vmin.u16 q8, q8, q0
	WORD $0xf35226d2	// vmin.u16 q9, q9, q1
	WORD $0xf35446c0	// vmax.u16 q10, q10, q0
	WORD $0xf35666c2	// vmax.u16 q11, q11, q1
merge16:
	WORD $0xf35006f2	// vmin.u16 q8, q8, q9
	WORD $0xf35446e6	// vmax.u16 q10, q10, q11
fold16:
	WORD $0xf3500ab1	// vpmin.u16 d16, d16, d17
	WORD $0xf3500ab0	// vpmin.u16 d16, d16, d16
	WORD $0xf3500ab0	// vpmin.u16 d16, d16, d16
	WORD $0xf3544aa5	// vpmax.u16 d20, d20, d21
	WORD $0xf3544aa4	// vpmax.u16 d20, d20, d20
	WORD $0xf3544aa4	// vpmax.u16 d20, d20, d20
	WORD $0xf4c3040d	// vst1.16 {d16[0]}, [r3]!
	WORD $0xf4c4440d	// vst1.16 {d20[0]}, [r4]!
	SUB.S $1, R5
	BNE col
done:
	RET
