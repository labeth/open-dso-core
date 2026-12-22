#include "textflag.h"

// hdSpans16: per-column inclusive min/max of uint16 samples. A column of
// eight samples or more is read in vectors, its last eight first, so no tail
// is left; a shorter one sample by sample.
TEXT ·hdSpans16(SB), NOSPLIT, $0-48
	MOVD s+0(FP), R0
	MOVD lo+8(FP), R1
	MOVD hi+16(FP), R2
	MOVD mn+24(FP), R3
	MOVD mx+32(FP), R4
	MOVD n+40(FP), R5
col:
	MOVWU.P 4(R1), R6	// a
	MOVWU.P 4(R2), R7	// b
	SUB R6, R7, R8
	ADD $1, R8, R8		// samples
	ADD R6<<1, R0, R9	// &s[a]
	CMP $8, R8
	BLT short
	ADD R8<<1, R9, R10
	SUB $16, R10, R10
	VLD1 (R10), [V0.H8]	// the last eight: least so far
	VORR V0.B16, V0.B16, V1.B16	// greatest so far
	CMP $32, R8
	BLT eights
blocks:
	VLD1.P 64(R9), [V4.H8, V5.H8, V6.H8, V7.H8]
	VUMIN V4.H8, V5.H8, V16.H8
	VUMAX V4.H8, V5.H8, V17.H8
	VUMIN V6.H8, V7.H8, V18.H8
	VUMAX V6.H8, V7.H8, V19.H8
	VUMIN V16.H8, V18.H8, V16.H8
	VUMAX V17.H8, V19.H8, V17.H8
	VUMIN V16.H8, V0.H8, V0.H8
	VUMAX V17.H8, V1.H8, V1.H8
	SUB $32, R8, R8
	CMP $32, R8
	BGE blocks
eights:
	CMP $8, R8
	BLE fold
	VLD1.P 16(R9), [V4.H8]
	VUMIN V4.H8, V0.H8, V0.H8
	VUMAX V4.H8, V1.H8, V1.H8
	SUB $8, R8, R8
	B eights
fold:
	WORD $0x6e71a800	// uminv h0, v0.8h
	WORD $0x6e70a821	// umaxv h1, v1.8h
	VST1.P V0.H[0], 2(R3)
	VST1.P V1.H[0], 2(R4)
	SUBS $1, R5, R5
	BNE col
	RET
short:
	MOVHU.P 2(R9), R6	// least
	MOVD R6, R7		// greatest
	SUBS $1, R8, R8
	BEQ store
each:
	MOVHU.P 2(R9), R10
	CMPW R6, R10
	CSELW LO, R10, R6, R6
	CMPW R7, R10
	CSELW HI, R10, R7, R7
	SUBS $1, R8, R8
	BNE each
store:
	MOVH.P R6, 2(R3)
	MOVH.P R7, 2(R4)
	SUBS $1, R5, R5
	BNE col
	RET
