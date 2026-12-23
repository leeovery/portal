package sourceguardtest

import "hash/fnv"

type nameDigest struct {
	length int
	digest uint64
}

// personalNames are the developer's own names, and those of projects and
// companies, that this public source has shown and mustn't again: each a length
// and an fnv.New64a sum of the name in lower case. A digest can be guessed, so a
// name the source has never shown doesn't belong here. Nor does an everyday
// word. One entry takes in the slash after its name, which without it turns up
// inside a common identifier.
var personalNames = []nameDigest{
	{4, 0xd5c712608440560f},
	{5, 0x11eef7a52aa51533},
	{5, 0x31746815f8a35068},
	{5, 0xa0556aa942f1fa77},
	{5, 0xd50ca0afa949a742},
	{5, 0xd990f3929d554158},
	{6, 0x62fc879cc10f6558},
	{6, 0xc81438939cff13dc},
	{7, 0xe1b12b5c6e9aebf7},
	{8, 0x1b87178202c0baaa},
	{8, 0xe307ef621677ec08},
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
	sum := fnv.New64a()
	for i := range len(text) {
		_, _ = sum.Write([]byte{asciiLower(text[i])})
		for _, name := range personalNames {
			if name.length == i+1 && name.digest == sum.Sum64() {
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
