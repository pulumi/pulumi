package require

type TestingT interface {
	Errorf(format string, args ...interface{})
	FailNow()
}

func True(t TestingT, value bool, msgAndArgs ...interface{})             {}
func Truef(t TestingT, value bool, msg string, args ...interface{})      {}
func Equal(t TestingT, expected, actual interface{}, msgAndArgs ...interface{}) {}
func Equalf(t TestingT, expected, actual interface{}, msg string, args ...interface{}) {
}
func FailNow(t TestingT, failureMessage string, msgAndArgs ...interface{}) {}
func FailNowf(t TestingT, failureMessage string, msg string, args ...interface{}) {
}

// Onlyf has no plain counterpart.
func Onlyf(t TestingT, msg string, args ...interface{}) {}

type Assertions struct{}

func New(t TestingT) *Assertions { return &Assertions{} }

func (a *Assertions) Equal(expected, actual interface{}, msgAndArgs ...interface{})        {}
func (a *Assertions) Equalf(expected, actual interface{}, msg string, args ...interface{}) {}
