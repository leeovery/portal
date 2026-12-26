package agents

import "github.com/leeovery/portal/internal/proctable"

// Reading is j with each process read by read.
func (j Judge) Reading(read func(pid int) (proctable.Process, error)) Judge {
	j.read = read
	return j
}
