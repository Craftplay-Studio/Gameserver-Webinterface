package slave

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Servers of a cluster exchange characters, dinos and items through a common
// folder in ~/clusters. A server sees nothing but its own folder, so its unit
// mounts ~/clusters/links/ID, a link to the folder of its cluster. The path is
// the same with and without the sandbox.

var clusterKey = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

func (a *Agent) clusterLink(id int64) string {
	return filepath.Join(a.cfg.Home, "clusters", "links", strconv.FormatInt(id, 10))
}

// joinCluster makes the folder of the cluster visible for the server, "" takes
// it out again. The folder itself always stays.
func (a *Agent) joinCluster(id int64, key string) error {
	link := a.clusterLink(id)
	if key == "" {
		if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if !clusterKey.MatchString(key) {
		return errors.New("ungültige Cluster-ID")
	}
	target := filepath.Join(a.cfg.Home, "clusters", key)
	if have, err := os.Readlink(link); err == nil && have == target {
		return os.MkdirAll(target, 0o750)
	}
	if err := errors.Join(os.MkdirAll(target, 0o750), os.MkdirAll(filepath.Dir(link), 0o750)); err != nil {
		return err
	}
	_ = os.Remove(link)
	return os.Symlink(target, link)
}

// clusterArgs adds the options of ARK. The same options in the start command
// would contradict them.
func (a *Agent) clusterArgs(id int64, key string, argv []string) []string {
	if key == "" {
		return argv
	}
	argv = slices.DeleteFunc(slices.Clone(argv), func(s string) bool {
		s = strings.ToLower(s)
		return strings.HasPrefix(s, "-clusterid=") || strings.HasPrefix(s, "-clusterdiroverride=") || s == "-notransferfromfiltering"
	})
	return append(argv, "-NoTransferFromFiltering", "-clusterid="+key, "-ClusterDirOverride="+a.clusterLink(id))
}
