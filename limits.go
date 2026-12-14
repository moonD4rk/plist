package plist

// The parsers and the encoder recurse once per level of nesting, and a stack overflow is fatal: recover
// cannot catch it. The limit counts containers inside one another, the same way in every format, so that
// what one format can hold the others can, and what Marshal writes Unmarshal reads.
const maxParseDepth = 128

type limitError string

func (e limitError) Error() string {
	return string(e)
}

func (limitError) Unwrap() error {
	return ErrLimitExceeded
}

const (
	errMaxDepthExceeded limitError = "plist: maximum nesting depth exceeded"
	errTooManyValues    limitError = "plist: document expands to too many values"
)

const minValueBudget = 1 << 19

// A binary plist that shares no containers holds at most one value per byte, so it never reaches the budget.
func valueBudget(size int) uint64 {
	if size > minValueBudget {
		return uint64(size)
	}
	return minValueBudget
}
