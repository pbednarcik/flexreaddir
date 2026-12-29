//go:build arm64 && !purego

#include "textflag.h"

// FRONT moves the lesser of the pairs at l and r to t, l's where the keys are
// equal, and steps t and the run it came from up. Clobbers R15 to R21, not R18.
#define FRONT(l, r, t) \
	LDP	(l), (R15, R16); \
	LDP	(r), (R17, R19); \
	ADD	$16, l, R20; \
	ADD	$16, r, R21; \
	CMP	R15, R17; \
	CSEL	LO, R17, R15, R15; \
	CSEL	LO, R19, R16, R16; \
	CSEL	LO, R21, r, r; \
	CSEL	LO, l, R20, l; \
	STP.P	(R15, R16), 16(t)

// BACK moves the greater of the pairs at l and r to the place below t, r's
// where the keys are equal, and steps t and the run it came from down.
// Clobbers as FRONT does.
#define BACK(l, r, t) \
	LDP	(l), (R15, R16); \
	LDP	(r), (R17, R19); \
	SUB	$16, l, R20; \
	SUB	$16, r, R21; \
	CMP	R15, R17; \
	CSEL	LO, R15, R17, R17; \
	CSEL	LO, R16, R19, R19; \
	CSEL	LO, R20, l, l; \
	CSEL	LO, r, R21, r; \
	STP.W	(R17, R19), -16(t)

// func mergeRound(to, l, r *sortPair, ln, rn, w int) (low, high int)
// A leaf with no frame and no call; w is at least one. R1 and R7 keep where r
// begins and where its last pair is.
TEXT ·mergeRound(SB), NOSPLIT, $0-64
	MOVD	to+0(FP), R11
	MOVD	l+8(FP), R3
	MOVD	r+16(FP), R4
	MOVD	ln+24(FP), R5
	MOVD	rn+32(FP), R6
	MOVD	w+40(FP), R2
	ADD	R5, R6, R12
	ADD	R12<<4, R11, R12
	ADD	R5<<4, R3, R5
	SUB	$16, R5, R5
	ADD	R6<<4, R4, R6
	SUB	$16, R6, R6
	MOVD	R4, R1
	MOVD	R6, R7
	PCALIGN	$32
loop:
	FRONT(R3, R4, R11)
	BACK(R5, R6, R12)
	SUBS	$1, R2, R2
	BNE	loop
	SUB	R1, R4, R4
	LSR	$4, R4, R4
	MOVD	R4, low+48(FP)
	SUB	R6, R7, R7
	LSR	$4, R7, R7
	MOVD	R7, high+56(FP)
	RET

// func mergeFour(to, from *sortPair, w int)
// A leaf with no frame and no call; w is at least one. R3 to R6 are the fronts
// and backs of the first two runs, R7 to R10 those of the others.
TEXT ·mergeFour(SB), NOSPLIT, $0-24
	MOVD	to+0(FP), R11
	MOVD	from+8(FP), R3
	MOVD	w+16(FP), R2
	LSL	$4, R2, R0
	ADD	R0, R3, R4
	ADD	R0, R4, R7
	ADD	R0, R7, R8
	SUB	$16, R4, R5
	SUB	$16, R7, R6
	SUB	$16, R8, R9
	ADD	R0, R9, R10
	ADD	R0<<1, R11, R13
	MOVD	R13, R12
	ADD	R0<<1, R13, R14
	PCALIGN	$32
loop:
	FRONT(R3, R4, R11)
	BACK(R5, R6, R12)
	FRONT(R7, R8, R13)
	BACK(R9, R10, R14)
	SUBS	$1, R2, R2
	BNE	loop
	RET
