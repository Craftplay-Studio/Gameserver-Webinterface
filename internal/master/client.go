package master

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/key"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

var errFingerprint = errors.New("Das Zertifikat des Slaves passt nicht zum Key")

// open sends one request to a slave. The certificate is pinned to the
// fingerprint in the slave key. The caller closes the body.
func open(ctx context.Context, sl Slave, method, path string, in any, header http.Header) (*http.Response, error) {
	k, err := key.Parse(sl.Key)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true, // replaced by the pin below
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 || sha256.Sum256(cs.PeerCertificates[0].Raw) != k.Fingerprint {
					return errFingerprint
				}
				return nil
			},
		},
	}
	var body io.Reader
	if raw, ok := in.(rawBody); ok {
		body = raw.Reader
	} else if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	url := "https://" + net.JoinHostPort(sl.Host, strconv.Itoa(sl.Port)) + path
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	for h := range header {
		req.Header.Set(h, header.Get(h))
	}
	req.Header.Set("Authorization", "Bearer "+k.Token())
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		if errors.Is(err, errFingerprint) {
			return nil, errFingerprint
		}
		return nil, fmt.Errorf("Slave %s ist nicht erreichbar", sl.Name)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var e proto.Error
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&e) != nil || e.Error == "" {
			e.Error = resp.Status
		}
		if resp.StatusCode == http.StatusNotFound && e.Error == "404 Not Found" {
			e.Error = "Der Slave ist veraltet, bitte aktualisieren"
		}
		return nil, errors.New(e.Error)
	}
	return resp, nil
}

// rawBody is sent as it is instead of as JSON.
type rawBody struct{ io.Reader }

// call is open with a JSON answer.
func call(ctx context.Context, sl Slave, method, path string, in, out any) error {
	resp, err := open(ctx, sl, method, path, in, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

// slaveCall is call with a timeout.
func slaveCall(sl Slave, timeout time.Duration, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return call(ctx, sl, method, path, in, out)
}
