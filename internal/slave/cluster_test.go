package slave

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestCluster(t *testing.T) {
	a, _ := modAgent(t, proto.ModsArk, "")
	const key = "abcdefgh234567"
	for _, bad := range []string{"../../etc/x", "ab", "ABCDEFGHIJ", "abcdefgh/x"} {
		if a.joinCluster(1, bad) == nil {
			t.Error(bad, "accepted")
		}
	}
	for _, id := range []int64{1, 2, 1} {
		if err := a.joinCluster(id, key); err != nil {
			t.Fatal(err)
		}
	}
	// What one server uploads is there for the other one.
	if err := os.WriteFile(filepath.Join(a.clusterLink(1), "765"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.clusterLink(2), "765")); err != nil {
		t.Fatal(err)
	}
	argv := a.clusterArgs(1, key, []string{"s", "Map?listen", "-clusterid=alt", "-NoTransferFromFiltering", "-ClusterDirOverride=/x", "-log"})
	if !slices.Equal(argv, []string{"s", "Map?listen", "-log", "-NoTransferFromFiltering", "-clusterid=" + key, "-ClusterDirOverride=" + a.clusterLink(1)}) {
		t.Fatal(argv)
	}
	if got := a.clusterArgs(1, "", []string{"s", "-clusterid=eigene"}); len(got) != 2 {
		t.Fatal("own options of a server without a cluster are gone", got)
	}
	for range 2 {
		if err := a.joinCluster(1, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(a.cfg.Home, "clusters", key, "765")); err != nil {
		t.Fatal("leaving deletes the folder", err)
	}
}
