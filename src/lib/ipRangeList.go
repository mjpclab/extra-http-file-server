package lib

import (
	"net/netip"
	"slices"
)

// ipRangeList holds masked, non-overlapping prefixes sorted by address.
type ipRangeList []netip.Prefix

func comparePrefix(a, b netip.Prefix) int {
	if c := a.Addr().Compare(b.Addr()); c != 0 {
		return c
	}
	return a.Bits() - b.Bits()
}

// newIPRangeList sorts masked prefixes and drops those covered by another prefix.
// CIDR prefixes are either nested or disjoint, and after sorting a supernet
// precedes its subnets, so comparing with the last kept prefix is enough.
func newIPRangeList(prefixes []netip.Prefix) ipRangeList {
	sorted := slices.Clone(prefixes)
	slices.SortFunc(sorted, comparePrefix)

	list := make(ipRangeList, 0, len(sorted))
	for _, prefix := range sorted {
		if len(list) > 0 && list[len(list)-1].Overlaps(prefix) {
			continue
		}
		list = append(list, prefix)
	}
	return list
}

func (list ipRangeList) BinaryMatchAddr(addr netip.Addr) bool {
	low := 0
	high := len(list) - 1
	for low <= high {
		mid := (low + high) >> 1
		if list[mid].Contains(addr) {
			return true
		}
		if addr.Compare(list[mid].Addr()) < 0 {
			high = mid - 1
		} else {
			low = mid + 1
		}
	}
	return false
}
