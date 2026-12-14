package a

import (
	"fmt"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type URN string

type stringer struct{}

func (stringer) String() string { return "stringer" }

type ptrStringer struct{}

func (*ptrStringer) String() string { return "ptrStringer" }

type concreteErr struct{}

func (concreteErr) Error() string { return "concreteErr" }

type formatter struct{}

func (formatter) String() string                 { return "formatter" }
func (formatter) Format(f fmt.State, verb rune) {}

// timeLike has a Format method that is not fmt.Formatter's.
type timeLike struct{}

func (timeLike) String() string               { return "timeLike" }
func (timeLike) Format(layout string) string { return layout }

type plain struct{ A int }

func reported(t require.TestingT, urn URN, ok bool, s stringer, e concreteErr, tl timeLike, p *ptrStringer) {
	require.FailNowf(t, "unexpected resource", "%v", urn) // want `a lone "%v" message is redundant; use FailNow and pass the argument directly`
	require.FailNowf(t, "unexpected", "%s", "text")       // want `a lone "%s" message is redundant; use FailNow`
	require.Truef(t, ok, "%v", s)                          // want `use True and pass`
	require.Equal(t, 1, 2, "%s", e)                        // want `use Equal and pass`
	assert.NoError(t, nil, "%v", tl)                       // want `use NoError and pass`
	require.True(t, ok, "%v", p)                           // want `use True and pass`
	require.New(t).Equalf(1, 2, "%v", urn)                 // want `use Equal and pass`
	require.FailNowf(t, "split", // want `use FailNow`
		"%v",
		urn)
}

func notReported(t require.TestingT, urn URN, ok bool, err error, f formatter, p plain, ps ptrStringer,
	st fmt.Stringer, msgs []interface{},
) {
	require.Equal(t, "%v", urn)
	require.FailNowf(t, "quoted", "%q", urn)
	require.FailNowf(t, "plus", "%+v", urn)
	require.FailNowf(t, "two", "%v %v", urn, urn)
	require.FailNowf(t, "two args", "%v", urn, urn)
	require.FailNowf(t, "error interface", "%v", err)
	require.FailNowf(t, "stringer interface", "%v", st)
	require.FailNowf(t, "formatter", "%v", f)
	require.FailNowf(t, "struct", "%v", p)
	require.FailNowf(t, "pointer receiver", "%v", ps)
	require.FailNowf(t, "spread", "%v", msgs...)
	require.True(t, ok, msgs...)
	require.Onlyf(t, "%v", urn)
	fmt.Printf("%v", urn)
}
