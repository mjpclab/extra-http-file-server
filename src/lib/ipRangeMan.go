package lib

import (
	"net/netip"
	"strings"
)

// ipv4MappedBits is the length of the "::ffff:" prefix of IPv4-mapped IPv6 addresses.
const ipv4MappedBits = 96

// IPRangeMan is immutable after construction and safe for concurrent matching.
type IPRangeMan struct {
	ipv4Ranges ipRangeList
	ipv6Ranges ipRangeList
}

// NewIPRangeMan builds a matcher from IPs or CIDRs; invalid entries are reported and skipped.
func NewIPRangeMan(strRanges []string) (man *IPRangeMan, errs []error) {
	var ipv4Prefixes, ipv6Prefixes []netip.Prefix

	for _, strRange := range strRanges {
		prefix, err := createRange(strRange)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		addr := prefix.Addr()
		if addr.Is4() {
			ipv4Prefixes = append(ipv4Prefixes, prefix)
		} else if addr.Is6() {
			ipv6Prefixes = append(ipv6Prefixes, prefix)
		}
	}

	man = &IPRangeMan{
		ipv4Ranges: newIPRangeList(ipv4Prefixes),
		ipv6Ranges: newIPRangeList(ipv6Prefixes),
	}
	return
}

func (man *IPRangeMan) MatchAddr(addr netip.Addr) bool {
	if addr.Is4() {
		return man.ipv4Ranges.BinaryMatchAddr(addr)
	} else if addr.Is6() {
		return man.ipv6Ranges.BinaryMatchAddr(addr)
	} else {
		return false
	}
}

func (man *IPRangeMan) MatchStringAddr(strAddr string) bool {
	addr, err := netip.ParseAddr(strAddr)
	if err != nil {
		return false
	}
	return man.MatchAddr(addr)
}

func (man *IPRangeMan) HasData() bool {
	return len(man.ipv4Ranges) > 0 || len(man.ipv6Ranges) > 0
}

func createRange(strRange string) (prefix netip.Prefix, err error) {
	if strings.Contains(strRange, "/") {
		prefix, err = netip.ParsePrefix(strRange)
	} else {
		var addr netip.Addr
		addr, err = netip.ParseAddr(strRange)
		if err == nil {
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
	}
	if err != nil {
		return
	}

	prefix = prefix.Masked()

	// Go reports IPv4 clients as plain IPv4 even on dual-stack listeners, so
	// convert IPv4-mapped prefixes to IPv4. Masking clears the "::ffff:" marker
	// when bits < 96, so a masked IPv4-mapped prefix always has at least 96 bits.
	if addr := prefix.Addr(); addr.Is4In6() {
		prefix = netip.PrefixFrom(addr.Unmap(), prefix.Bits()-ipv4MappedBits)
	}

	return prefix, nil
}
