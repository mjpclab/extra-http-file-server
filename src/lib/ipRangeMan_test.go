package lib

import (
	"fmt"
	"math/rand"
	"sync"
	"testing"
)

func mustNewIPRangeMan(t *testing.T, ranges ...string) *IPRangeMan {
	t.Helper()
	man, errs := NewIPRangeMan(ranges)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	return man
}

func TestIPRangeMan_MatchStringAddr(t *testing.T) {
	tests := []struct {
		name    string
		ranges  []string
		addr    string
		matched bool
	}{
		{"basic ipv4 range", []string{"192.168.2.0/24", "192.168.3.0/24", "192.168.1.0/24"}, "192.168.1.5", true},
		{"basic ipv4 range middle", []string{"192.168.2.0/24", "192.168.3.0/24", "192.168.1.0/24"}, "192.168.2.6", true},
		{"basic ipv4 range last", []string{"192.168.2.0/24", "192.168.3.0/24", "192.168.1.0/24"}, "192.168.3.7", true},
		{"basic ipv4 outside", []string{"192.168.2.0/24", "192.168.3.0/24", "192.168.1.0/24"}, "192.168.4.8", false},
		{"single ipv4", []string{"172.16.1.1"}, "172.16.1.1", true},
		{"single ipv4 neighbor", []string{"172.16.1.1"}, "172.16.1.2", false},
		{"basic ipv6 range", []string{"fe80::1/64"}, "fe80::ff", true},
		{"basic ipv6 outside", []string{"fe80::1/64"}, "ff80::ff", false},

		{"subnets after supernet", []string{"10.0.0.0/8", "10.1.0.0/16", "10.2.0.0/16"}, "10.5.0.1", true},
		{"supernet added last", []string{"10.1.0.0/16", "10.2.0.0/16", "10.0.0.0/8"}, "10.200.0.1", true},
		{"single address inside supernet", []string{"172.16.0.0/12", "172.16.5.5", "172.20.0.0/16"}, "172.30.1.1", true},
		{"outside all nested ranges", []string{"10.0.0.0/8", "10.1.0.0/16"}, "11.0.0.1", false},
		{"ipv6 nested", []string{"2001:db8::/32", "2001:db8:1::/48", "2001:db8:2::/48"}, "2001:db8:9::1", true},
		{"ipv6 outside nested", []string{"2001:db8::/32", "2001:db8:1::/48"}, "2001:db9::1", false},
		{"duplicate ranges", []string{"192.168.0.0/24", "192.168.0.0/24"}, "192.168.0.9", true},

		{"ipv4 non-canonical prefix low", []string{"192.168.1.100", "192.168.1.200/24"}, "192.168.1.0", true},
		{"ipv4 non-canonical prefix mid", []string{"192.168.1.100", "192.168.1.200/24"}, "192.168.1.50", true},
		{"ipv4 non-canonical prefix high", []string{"192.168.1.100", "192.168.1.200/24"}, "192.168.1.255", true},
		{"ipv4 non-canonical prefix outside", []string{"192.168.1.100", "192.168.1.200/24"}, "192.168.2.1", false},
		{"ipv6 non-canonical prefix", []string{"2001:db8::5", "2001:db8::ff/64"}, "2001:db8::1", true},

		{"ipv4 /0 first", []string{"0.0.0.0/0", "10.0.0.0/8"}, "203.0.113.9", true},
		{"ipv4 /0 last", []string{"10.0.0.0/8", "0.0.0.0/0"}, "203.0.113.9", true},
		{"ipv6 /0", []string{"2001:db8::/32", "::/0"}, "2001:4860::8888", true},
		{"ipv4 /0 does not cover ipv6", []string{"0.0.0.0/0"}, "2001:db8::1", false},

		{"below first range", []string{"10.0.1.0/24", "10.0.3.0/24"}, "10.0.0.255", false},
		{"first address of first range", []string{"10.0.1.0/24", "10.0.3.0/24"}, "10.0.1.0", true},
		{"gap between ranges", []string{"10.0.1.0/24", "10.0.3.0/24"}, "10.0.2.128", false},
		{"last address of last range", []string{"10.0.1.0/24", "10.0.3.0/24"}, "10.0.3.255", true},
		{"above last range", []string{"10.0.1.0/24", "10.0.3.0/24"}, "10.0.4.0", false},

		{"invalid address", []string{"10.0.0.0/8"}, "not-an-ip", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			man := mustNewIPRangeMan(t, tt.ranges...)
			if got := man.MatchStringAddr(tt.addr); got != tt.matched {
				t.Errorf("MatchStringAddr(%q) = %v, want %v", tt.addr, got, tt.matched)
			}
		})
	}
}

func TestIPRangeMan_SubnetsAbsorbedBySupernet(t *testing.T) {
	tests := []struct {
		name   string
		ranges []string
		get    func(*IPRangeMan) ipRangeList
		want   []string
	}{
		{
			"ipv4",
			[]string{"10.1.0.0/16", "10.2.3.4", "10.0.0.0/8", "10.3.0.0/16", "192.168.0.0/16"},
			func(m *IPRangeMan) ipRangeList { return m.ipv4Ranges },
			[]string{"10.0.0.0/8", "192.168.0.0/16"},
		},
		{
			"ipv6",
			[]string{"2001:db8:1::/48", "2001:db8::/32", "2001:db8:2::1", "fe80::1/64"},
			func(m *IPRangeMan) ipRangeList { return m.ipv6Ranges },
			[]string{"2001:db8::/32", "fe80::/64"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertRanges(t, tt.name, tt.get(mustNewIPRangeMan(t, tt.ranges...)), tt.want)
		})
	}
}

func TestIPRangeMan_InvalidEntries(t *testing.T) {
	man, errs := NewIPRangeMan([]string{"10.0.0.0/8", "bad", "1.2.3.4/33", "192.168.0.1"})
	if len(errs) != 2 {
		t.Errorf("got %d errors, want 2: %v", len(errs), errs)
	}
	if !man.MatchStringAddr("10.1.1.1") || !man.MatchStringAddr("192.168.0.1") {
		t.Error("valid entries should still be matched")
	}
}

func TestIPRangeMan_HasData(t *testing.T) {
	empty, _ := NewIPRangeMan(nil)
	if empty.HasData() {
		t.Error("empty matcher should have no data")
	}
	if !mustNewIPRangeMan(t, "::1").HasData() {
		t.Error("matcher with ipv6 range should have data")
	}
}

func TestIPRangeMan_ConcurrentMatch(t *testing.T) {
	man := mustNewIPRangeMan(t, "10.2.0.0/16", "10.0.0.0/8", "192.168.1.0/24", "2001:db8::/32")

	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			addr := fmt.Sprintf("10.%d.0.1", i)
			if !man.MatchStringAddr(addr) {
				t.Errorf("%s should match", addr)
			}
			if man.MatchStringAddr("172.16.0.1") {
				t.Error("172.16.0.1 should not match")
			}
		}()
	}
	wg.Wait()
}

func TestIPRangeMan_LargeList(t *testing.T) {
	const count = 100_000
	rng := rand.New(rand.NewSource(1))

	ranges := make([]string, 0, count)
	for i := range count {
		ranges = append(ranges, fmt.Sprintf("%d.%d.%d.0/24", 1+i>>16, (i>>8)&0xff, i&0xff))
	}
	rng.Shuffle(len(ranges), func(i, j int) { ranges[i], ranges[j] = ranges[j], ranges[i] })

	man := mustNewIPRangeMan(t, ranges...)
	if len(man.ipv4Ranges) != count {
		t.Fatalf("got %d ranges, want %d", len(man.ipv4Ranges), count)
	}
	if !man.MatchStringAddr("1.0.0.7") || !man.MatchStringAddr("2.134.159.200") {
		t.Error("expected addresses inside loaded ranges to match")
	}
	if man.MatchStringAddr("200.0.0.1") {
		t.Error("200.0.0.1 should not match")
	}
}

func TestIPRangeMan_IPv4MappedRules(t *testing.T) {
	tests := []struct {
		name     string
		ranges   []string
		wantIPv4 []string
		wantIPv6 []string
	}{
		{"mapped single address", []string{"::ffff:10.1.1.1"}, []string{"10.1.1.1/32"}, nil},
		{"mapped prefix", []string{"::ffff:10.0.0.0/104"}, []string{"10.0.0.0/8"}, nil},
		{"mapped non-canonical prefix", []string{"::ffff:10.1.2.3/104"}, []string{"10.0.0.0/8"}, nil},
		{"whole mapped space", []string{"::ffff:0.0.0.0/96"}, []string{"0.0.0.0/0"}, nil},
		{"wider than mapped space stays ipv6", []string{"::ffff:0.0.0.0/80"}, nil, []string{"::/80"}},
		{"merged with plain ipv4", []string{"10.1.0.0/16", "::ffff:10.0.0.0/104", "10.2.3.4"}, []string{"10.0.0.0/8"}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			man := mustNewIPRangeMan(t, tt.ranges...)
			assertRanges(t, "ipv4", man.ipv4Ranges, tt.wantIPv4)
			assertRanges(t, "ipv6", man.ipv6Ranges, tt.wantIPv6)
		})
	}
}

func TestIPRangeMan_IPv4MappedRuleMatchesPlainClient(t *testing.T) {
	man := mustNewIPRangeMan(t, "::ffff:10.0.0.0/104")
	if !man.MatchStringAddr("10.1.1.1") {
		t.Error("10.1.1.1 should match ::ffff:10.0.0.0/104")
	}
	if man.MatchStringAddr("11.0.0.1") {
		t.Error("11.0.0.1 should not match ::ffff:10.0.0.0/104")
	}
}

func assertRanges(t *testing.T, label string, got ipRangeList, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Errorf("%s: got %v, want %v", label, got, want)
		}
	}
}

func TestCreateRange(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"10.1.1.1", "10.1.1.1/32"},
		{"192.168.1.0/24", "192.168.1.0/24"},
		{"192.168.1.200/24", "192.168.1.0/24"},
		{"2001:db8::1", "2001:db8::1/128"},
		{"2001:db8::ff/64", "2001:db8::/64"},
		{"::ffff:10.1.1.1", "10.1.1.1/32"},
		{"::ffff:10.1.2.3/104", "10.0.0.0/8"},
		{"::ffff:1.2.3.4/80", "::/80"},
		{"::ffff:1.2.3.4/95", "::fffe:0:0/95"},
		{"::ffff:1.2.3.4/96", "0.0.0.0/0"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := createRange(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != tt.want {
				t.Errorf("createRange(%q) = %s, want %s", tt.input, got, tt.want)
			}
		})
	}
}

func TestCreateRange_Invalid(t *testing.T) {
	for _, input := range []string{"", "bad", "10.0.0.256", "10.0.0.0/33", "2001:db8::/129"} {
		if _, err := createRange(input); err == nil {
			t.Errorf("createRange(%q) should fail", input)
		}
	}
}
