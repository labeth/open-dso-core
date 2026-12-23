#include "textflag.h"

// minMax16Spans: per-column inclusive min/max over uint16 samples. A run of 8
// or more goes through the vector unit, 32 samples a step, its end by loads
// that overlap what was seen; a shorter one through the core.
//
// The extremes across a register are written as words: umaxv/uminv h, v.8h.
TEXT ·minMax16Spans(SB), NOSPLIT, $0-48
	MOVD s+0(FP), R0
	MOVD lo+8(FP), R1
	MOVD hi+16(FP), R2
	MOVD mn+24(FP), R3
	MOVD mx+32(FP), R4
	MOVD n+40(FP), R5
	CMP $0, R5
	BLE done
col:
	MOVW.P 4(R1), R6	// a
	MOVW.P 4(R2), R7	// b
	SUB R6, R7, R8
	ADD $1, R8		// samples, 1 or more
	ADD R6<<1, R0, R9	// the first
	ADD R8<<1, R9, R10	// past the last
	CMP $8, R8
	BGE vec
	MOVHU.P 2(R9), R6
	MOVD R6, R7
scalar:
	CMP R10, R9
	BEQ store
	MOVHU.P 2(R9), R11
	CMP R6, R11
	CSEL LO, R11, R6, R6
	CMP R7, R11
	CSEL HI, R11, R7, R7
	B scalar
store:
	MOVH.P R6, 2(R3)
	MOVH.P R7, 2(R4)
	SUBS $1, R5, R5
	BNE col
	RET

vec:
	VLD1 (R9), [V0.H8]	// the least and the largest so far
	VORR V0.B16, V0.B16, V1.B16
	CMP $32, R8
	BLT eights
	SUB $64, R10, R12	// the last place 32 can be read at
	VORR V0.B16, V0.B16, V2.B16
	VORR V0.B16, V0.B16, V3.B16
block:
	VLD1.P 64(R9), [V4.H8, V5.H8, V6.H8, V7.H8]
	VUMIN V4.H8, V0.H8, V0.H8
	VUMAX V4.H8, V1.H8, V1.H8
	VUMIN V5.H8, V2.H8, V2.H8
	VUMAX V5.H8, V3.H8, V3.H8
	VUMIN V6.H8, V0.H8, V0.H8
	VUMAX V6.H8, V1.H8, V1.H8
	VUMIN V7.H8, V2.H8, V2.H8
	VUMAX V7.H8, V3.H8, V3.H8
	CMP R12, R9
	BLS block
	VUMIN V2.H8, V0.H8, V0.H8
	VUMAX V3.H8, V1.H8, V1.H8
eights:
	SUB $16, R10, R12	// the last place 8 can be read at
eight:
	CMP R12, R9
	BHI last
	VLD1.P 16(R9), [V4.H8]
	VUMIN V4.H8, V0.H8, V0.H8
	VUMAX V4.H8, V1.H8, V1.H8
	B eight
last:
	VLD1 (R12), [V4.H8]
	VUMIN V4.H8, V0.H8, V0.H8
	VUMAX V4.H8, V1.H8, V1.H8
	WORD $0x6e71a800	// uminv h0, v0.8h
	WORD $0x6e70a821	// umaxv h1, v1.8h
	VST1.P V0.H[0], 2(R3)
	VST1.P V1.H[0], 2(R4)
	SUBS $1, R5, R5
	BNE col
done:
	RET
