package param

import "testing"

func TestNormalizeFiltersEmptyRewriteHostKeys(t *testing.T) {
	param := &Param{
		RewriteHosts:     [][2]string{{"", "/a"}, {"^a", "/a"}},
		RewriteHostsPost: [][2]string{{"", "/b"}, {"^b", "/b"}},
		RewriteHostsEnd:  [][2]string{{"", "/c"}, {"^c", "/c"}},
	}

	param.normalize()

	cases := map[string][][2]string{
		"RewriteHosts":     param.RewriteHosts,
		"RewriteHostsPost": param.RewriteHostsPost,
		"RewriteHostsEnd":  param.RewriteHostsEnd,
	}
	for name, rules := range cases {
		if len(rules) != 1 || rules[0][0] == "" {
			t.Errorf("%s: expected only the non-empty rule, got %v", name, rules)
		}
	}
}
