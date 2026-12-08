package agent

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ConfigFromEnv reads the Egress's configuration through lookup, which has
// the signature of os.LookupEnv:
//
//   - ACOUSTIC_URL: the Host's web address, https:// (http:// only for
//     localhost); required;
//   - ACOUSTIC_PAIRING_TOKEN: the token from Add egress, needed until the
//     Egress is paired;
//   - ACOUSTIC_EGRESS_DATA_DIR: where the credential is kept, /data by
//     default;
//   - ACOUSTIC_EGRESS_ALLOW and ACOUSTIC_EGRESS_ALLOW_ANY: see
//     AllowlistFromEnv.
func ConfigFromEnv(lookup func(string) (string, bool)) (Config, error) {
	get := func(name string) string {
		v, _ := lookup(name)
		return strings.TrimSpace(v)
	}
	c := Config{
		URL:          hostURL(get("ACOUSTIC_URL")),
		PairingToken: get("ACOUSTIC_PAIRING_TOKEN"),
		DataDir:      get("ACOUSTIC_EGRESS_DATA_DIR"),
	}
	if c.DataDir == "" {
		c.DataDir = "/data"
	}
	var errs []error
	if err := checkHostURL(c.URL); err != nil {
		errs = append(errs, err)
	}
	allow, err := AllowlistFromEnv(lookup)
	if err != nil {
		errs = append(errs, err)
	}
	c.Dialer = &Dialer{Allow: allow}
	return c, errors.Join(errs...)
}

// checkHostURL accepts an https:// URL, or http:// to localhost.
func checkHostURL(s string) error {
	u, err := url.Parse(s)
	bad := fmt.Errorf("ACOUSTIC_URL must be the Host's https:// address, e.g. https://music.example.org; got %q", s)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return bad
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if h := u.Hostname(); h == "localhost" || net.ParseIP(h).IsLoopback() {
			return nil
		}
	}
	return bad
}
