//go:build amd64 && !purego

#include "textflag.h"

// FRONT moves the lesser of the pairs at l and r to t, l's where the keys are
// equal, and steps the run it came from up. Clobbers AX, R14 and X0.
#define FRONT(l, r, t) \
	MOVQ	(r), AX; \
	MOVQ	l, R14; \
	CMPQ	AX, (l); \
	CMOVQCS	r, R14; \
	MOVUPS	(R14), X0; \
	MOVUPS	X0, t; \
	LEAQ	16(r), AX; \
	CMOVQCS	AX, r; \
	LEAQ	16(l), AX; \
	CMOVQCC	AX, l

// BACK moves the greater of the pairs at l and r to t, r's where the keys are
// equal, and steps the run it came from down. Clobbers as FRONT does.
#define BACK(l, r, t) \
	MOVQ	(r), AX; \
	MOVQ	r, R14; \
	CMPQ	AX, (l); \
	CMOVQCS	l, R14; \
	MOVUPS	(R14), X0; \
	MOVUPS	X0, t; \
	LEAQ	-16(l), AX; \
	CMOVQCS	AX, l; \
	LEAQ	-16(r), AX; \
	CMOVQCC	AX, r

// func mergeRound(to, l, r *sortPair, ln, rn, w int) (low, high int)
// A leaf with no frame and no call; w is at least one. R10 and R11 keep where
// r begins and where its last pair is.
TEXT ·mergeRound(SB), NOSPLIT, $0-64
	MOVQ	to+0(FP), DI
	MOVQ	l+8(FP), SI
	MOVQ	r+16(FP), BX
	MOVQ	ln+24(FP), R8
	MOVQ	rn+32(FP), R9
	MOVQ	w+40(FP), CX
	SHLQ	$4, R8
	SHLQ	$4, R9
	LEAQ	-16(DI)(R8*1), DX
	ADDQ	R9, DX
	LEAQ	-16(SI)(R8*1), R8
	LEAQ	-16(BX)(R9*1), R9
	MOVQ	BX, R10
	MOVQ	R9, R11
	PCALIGN	$32
loop:
	FRONT(SI, BX, (DI))
	BACK(R8, R9, (DX))
	ADDQ	$16, DI
	SUBQ	$16, DX
	DECQ	CX
	JNE	loop
	SUBQ	R10, BX
	SHRQ	$4, BX
	MOVQ	BX, low+48(FP)
	SUBQ	R9, R11
	SHRQ	$4, R11
	MOVQ	R11, high+56(FP)
	RET

// func mergeFour(to, from *sortPair, w int)
// A leaf with no frame and no call; w is at least one. SI, BX, R8 and R9 are
// the fronts and backs of the first two runs, R10 to R13 those of the others,
// whose places in to are R15 behind the first two's.
TEXT ·mergeFour(SB), NOSPLIT, $0-24
	MOVQ	to+0(FP), DI
	MOVQ	from+8(FP), SI
	MOVQ	w+16(FP), CX
	MOVQ	CX, R15
	SHLQ	$4, R15
	LEAQ	(SI)(R15*1), BX
	LEAQ	(BX)(R15*1), R10
	LEAQ	(R10)(R15*1), R11
	LEAQ	-16(BX), R8
	LEAQ	-16(R10), R9
	LEAQ	-16(R11), R12
	LEAQ	(R12)(R15*1), R13
	SHLQ	$1, R15
	LEAQ	-16(DI)(R15*1), DX
	PCALIGN	$32
loop:
	FRONT(SI, BX, (DI))
	BACK(R8, R9, (DX))
	FRONT(R10, R11, (DI)(R15*1))
	BACK(R12, R13, (DX)(R15*1))
	ADDQ	$16, DI
	SUBQ	$16, DX
	DECQ	CX
	JNE	loop
	RET
