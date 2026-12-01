package forgejo

import "testing"

func TestParseRepository(t *testing.T) {
	p, err := NewProvider(Config{
		Token:       "t",
		Scheme:      "http",
		DefaultHost: "192.168.1.116:30142",
		SSHHosts:    []string{"forgejo"},
		Hosts:       []string{"192.168.1.116:30142", "192.168.1.116:30143", "git.example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		remote string
		ok     bool
		host   string
		owner  string
		repo   string
	}{
		{"insteadOf alias", "forgejo:jordan/android.git", true, "192.168.1.116:30142", "jordan", "android"},
		{"ssh url", "ssh://git@192.168.1.116:30143/jordan/android.git", true, "192.168.1.116:30143", "jordan", "android"},
		{"https url", "https://git.example.com/jordan/android", true, "git.example.com", "jordan", "android"},
		{"scp style", "git@git.example.com:jordan/android.git", true, "git.example.com", "jordan", "android"},
		{"ssh alias", "ssh://forgejo/jordan/android.git", true, "192.168.1.116:30142", "jordan", "android"},
		{"foreign host", "https://github.com/foo/bar.git", false, "", "", ""},
		{"empty", "", false, "", "", ""},
		{"no owner", "forgejo:android.git", false, "", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, ok := p.ParseRepository(tc.remote)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			if repo.Host != tc.host || repo.Owner != tc.owner || repo.Name != tc.repo {
				t.Fatalf("got %+v, want host=%s owner=%s name=%s", repo, tc.host, tc.owner, tc.repo)
			}
			if repo.Provider != providerName {
				t.Fatalf("provider = %q", repo.Provider)
			}
		})
	}
}

func TestParseRepositoryAliasNeedsSingleHost(t *testing.T) {
	p, err := NewProvider(Config{Token: "t", Scheme: "http", Hosts: []string{"a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.ParseRepository("forgejo:jordan/android.git"); ok {
		t.Fatal("ambiguous hostless alias must be rejected when several hosts are configured")
	}
}
