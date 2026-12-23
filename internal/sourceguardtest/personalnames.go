package sourceguardtest

const (
	fnvOffset64 = 14695981039346656037
	fnvPrime64  = 1099511628211
)

type nameDigest struct {
	length int
	digest uint64
}

// personalNames are the developer's own name and those of the projects and
// companies they work with, which the public source mustn't show: each a length
// and an fnv.New64a sum of the name in lower case, so that this list doesn't
// show them either. A name that is also an everyday word can't join it.
var personalNames = []nameDigest{
	{4, 0xd5c712608440560f},
	{5, 0x11eef7a52aa51533},
	{5, 0x31746815f8a35068},
	{5, 0xa0556aa942f1fa77},
	{5, 0xd50ca0afa949a742},
	{5, 0xd990f3929d554158},
	{6, 0x62fc879cc10f6558},
	{6, 0xc0ac850139a85172},
	{6, 0xc81438939cff13dc},
	{7, 0xe1b12b5c6e9aebf7},
	{8, 0x1b87178202c0baaa},
	{9, 0x93170a9f678440be},
	{9, 0xde98612c4489ed6c},
	{11, 0x0ba516b28af98dac},
	{11, 0x235d3f20fef4bfbf},
	{17, 0x87abba53b5102831},
}

// FindPersonalNames returns the offset in text of each personal name, in any
// case, inside a longer word or not.
func FindPersonalNames(text string) []int {
	var found []int
	longest := 0
	for _, name := range personalNames {
		longest = max(longest, name.length)
	}
	for start := range len(text) {
		if startsPersonalName(text[start:min(start+longest, len(text))]) {
			found = append(found, start)
		}
	}
	return found
}

func startsPersonalName(text string) bool {
	sum := uint64(fnvOffset64)
	for i := range len(text) {
		sum = (sum ^ uint64(asciiLower(text[i]))) * fnvPrime64
		for _, name := range personalNames {
			if name.digest == sum && name.length == i+1 {
				return true
			}
		}
	}
	return false
}

// asciiLower folds a byte alone, as folding the text whole can move the offsets
// after a letter whose cases differ in length.
func asciiLower(b byte) byte {
	if 'A' <= b && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
