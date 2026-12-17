/*
	Copyright NetFoundry Inc.

	Licensed under the Apache License, Version 2.0 (the "License");
	you may not use this file except in compliance with the License.
	You may obtain a copy of the License at

	https://www.apache.org/licenses/LICENSE-2.0

	Unless required by applicable law or agreed to in writing, software
	distributed under the License is distributed on an "AS IS" BASIS,
	WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
	See the License for the specific language governing permissions and
	limitations under the License.
*/

package xweb

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	gotls "crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/openziti/foundation/v2/tlz"
	"github.com/openziti/identity"
	"github.com/stretchr/testify/require"
)

const (
	testCurveName  = "X25519"
	testCipherName = "TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384"
)

func newTlsTestIdentity() (identity.Identity, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "xweb test CA"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDer, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, caKey.Public(), caKey)
	if err != nil {
		return nil, err
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "xweb test leaf"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1).To4()},
	}
	leafDer, err := x509.CreateCertificate(rand.Reader, leafTemplate, caTemplate, leafKey.Public(), caKey)
	if err != nil {
		return nil, err
	}
	leafKeyDer, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		return nil, err
	}

	leafPem := "pem:" + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDer}))
	return identity.LoadIdentity(identity.Config{
		Key:        "pem:" + string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: leafKeyDer})),
		Cert:       leafPem,
		ServerCert: leafPem,
		CA:         "pem:" + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDer})),
	})
}

func resetTlzConfig() {
	tlz.SetConfig(nil)
}

func newTlsTestServer(optionsMap map[interface{}]interface{}) (*Server, error) {
	id, err := newTlsTestIdentity()
	if err != nil {
		return nil, err
	}

	serverConfig := &ServerConfig{
		Name:       "tls-test",
		Identity:   id,
		BindPoints: []BindPoint{errListenerBindPoint{}},
	}
	serverConfig.Options.Default()
	if err = serverConfig.Options.Parse(optionsMap); err != nil {
		return nil, err
	}

	instance := NewDefaultInstance(NewRegistryMap(), id)
	instance.DemuxFactory = emptyDemuxFactory{}

	return NewServer(instance, serverConfig)
}

var _ DemuxFactory = emptyDemuxFactory{}

type emptyDemuxFactory struct{}

func (emptyDemuxFactory) Build([]ApiHandler) (DemuxHandler, error) {
	return &DemuxHandlerImpl{}, nil
}

func Test_TlsVersionOptions_Parse(t *testing.T) {
	t.Run("options without TLS keys set nothing", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()

		err := options.Parse(map[interface{}]interface{}{})

		req.NoError(err)
		req.Equal(&tlz.Config{}, options.TlsConfig)
		req.Zero(options.MinTLSVersion)
		req.Zero(options.MaxTLSVersion)
	})

	t.Run("the flat minTLSVersion sets only the minimum", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()

		err := options.Parse(map[interface{}]interface{}{"minTLSVersion": "TLS1.3"})

		req.NoError(err)
		req.Equal(&tlz.Config{MinVersion: gotls.VersionTLS13}, options.TlsConfig)
		req.Equal(gotls.VersionTLS13, options.MinTLSVersion)
		req.Zero(options.MaxTLSVersion)
	})

	t.Run("the flat maxTLSVersion sets only the maximum", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()

		err := options.Parse(map[interface{}]interface{}{"maxTLSVersion": "TLS1.2"})

		req.NoError(err)
		req.Equal(&tlz.Config{MaxVersion: gotls.VersionTLS12}, options.TlsConfig)
		req.Zero(options.MinTLSVersion)
		req.Equal(gotls.VersionTLS12, options.MaxTLSVersion)
	})

	t.Run("the flat curvePreferences and cipherSuites are ignored", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()
		optionsMap := map[interface{}]interface{}{
			"curvePreferences": []interface{}{testCurveName},
			"cipherSuites":     []interface{}{testCipherName},
		}

		err := options.Parse(optionsMap)

		req.NoError(err)
		req.Equal(&tlz.Config{}, options.TlsConfig)
	})

	t.Run("the tls section sets all four keys", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()
		optionsMap := map[interface{}]interface{}{
			"tls": map[interface{}]interface{}{
				"minTLSVersion":    "TLS1.2",
				"maxTLSVersion":    "TLS1.2",
				"curvePreferences": []interface{}{testCurveName},
				"cipherSuites":     []interface{}{testCipherName},
			},
		}
		expected := &tlz.Config{
			MinVersion:       gotls.VersionTLS12,
			MaxVersion:       gotls.VersionTLS12,
			CurvePreferences: []gotls.CurveID{gotls.X25519},
			CipherSuites:     []uint16{gotls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384},
		}

		err := options.Parse(optionsMap)

		req.NoError(err)
		req.Equal(expected, options.TlsConfig)
		req.Equal(gotls.VersionTLS12, options.MinTLSVersion)
		req.Equal(gotls.VersionTLS12, options.MaxTLSVersion)
	})

	t.Run("a defined tls section makes the flat keys ignored", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()
		optionsMap := map[interface{}]interface{}{
			"minTLSVersion": "TLS1.3",
			"maxTLSVersion": "TLS1.3",
			"tls": map[interface{}]interface{}{
				"maxTLSVersion": "TLS1.2",
			},
		}

		err := options.Parse(optionsMap)

		req.NoError(err)
		req.Equal(&tlz.Config{MaxVersion: gotls.VersionTLS12}, options.TlsConfig)
	})

	t.Run("a tls section with no value is defined and empty", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()
		optionsMap := map[interface{}]interface{}{
			"minTLSVersion": "TLS1.3",
			"tls":           nil,
		}

		err := options.Parse(optionsMap)

		req.NoError(err)
		req.Equal(&tlz.Config{}, options.TlsConfig)
	})

	t.Run("a flat TLS1.1 fails", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()

		err := options.Parse(map[interface{}]interface{}{"minTLSVersion": "TLS1.1"})

		req.ErrorContains(err, "TLS1.1")
	})

	t.Run("a TLS1.0 in the tls section fails", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()
		optionsMap := map[interface{}]interface{}{
			"tls": map[interface{}]interface{}{"minTLSVersion": "TLS1.0"},
		}

		err := options.Parse(optionsMap)

		req.ErrorContains(err, "TLS1.0")
	})

	t.Run("a tls value that is not a map fails", func(t *testing.T) {
		req := require.New(t)
		options := &TlsVersionOptions{}
		options.Default()

		err := options.Parse(map[interface{}]interface{}{"tls": "TLS1.3"})

		req.ErrorContains(err, "tls")
	})
}

func Test_TlsVersionOptions_Validate(t *testing.T) {
	t.Run("options without TLS keys are valid", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()
		options := &TlsVersionOptions{}
		options.Default()
		req.NoError(options.Parse(map[interface{}]interface{}{}))

		err := options.Validate()

		req.NoError(err)
	})

	t.Run("a minimum above the maximum fails", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()
		options := &TlsVersionOptions{}
		options.Default()
		optionsMap := map[interface{}]interface{}{
			"minTLSVersion": "TLS1.3",
			"maxTLSVersion": "TLS1.2",
		}
		req.NoError(options.Parse(optionsMap))

		err := options.Validate()

		req.Error(err)
	})

	t.Run("a maximum below the process-wide minimum fails", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()
		tlz.SetConfig(&tlz.Config{MinVersion: gotls.VersionTLS13})
		options := &TlsVersionOptions{}
		options.Default()
		optionsMap := map[interface{}]interface{}{
			"tls": map[interface{}]interface{}{"maxTLSVersion": "TLS1.2"},
		}
		req.NoError(options.Parse(optionsMap))

		err := options.Validate()

		req.Error(err)
	})
}

func Test_NewServer_TlsOptions(t *testing.T) {
	t.Run("options without TLS keys keep the identity's settings", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()
		tlz.SetConfig(&tlz.Config{
			MinVersion:       gotls.VersionTLS13,
			CurvePreferences: []gotls.CurveID{gotls.CurveP384},
		})

		server, err := newTlsTestServer(map[interface{}]interface{}{})

		req.NoError(err)
		tlsConfig := server.HttpServers[0].TLSConfig
		req.Equal(uint16(gotls.VersionTLS13), tlsConfig.MinVersion)
		req.Equal(uint16(gotls.VersionTLS13), tlsConfig.MaxVersion)
		req.Equal([]gotls.CurveID{gotls.CurveP384}, tlsConfig.CurvePreferences)
		req.Equal(tlz.GetCipherSuites(), tlsConfig.CipherSuites)
	})

	t.Run("the flat maxTLSVersion overrides only the maximum", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()

		server, err := newTlsTestServer(map[interface{}]interface{}{"maxTLSVersion": "TLS1.2"})

		req.NoError(err)
		tlsConfig := server.HttpServers[0].TLSConfig
		req.Equal(uint16(gotls.VersionTLS12), tlsConfig.MinVersion)
		req.Equal(uint16(gotls.VersionTLS12), tlsConfig.MaxVersion)
		req.Empty(tlsConfig.CurvePreferences)
		req.Equal(tlz.GetCipherSuites(), tlsConfig.CipherSuites)
	})

	t.Run("the tls section minTLSVersion overrides only the minimum", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()
		optionsMap := map[interface{}]interface{}{
			"tls": map[interface{}]interface{}{"minTLSVersion": "TLS1.3"},
		}

		server, err := newTlsTestServer(optionsMap)

		req.NoError(err)
		tlsConfig := server.HttpServers[0].TLSConfig
		req.Equal(uint16(gotls.VersionTLS13), tlsConfig.MinVersion)
		req.Equal(uint16(gotls.VersionTLS13), tlsConfig.MaxVersion)
		req.Empty(tlsConfig.CurvePreferences)
		req.Equal(tlz.GetCipherSuites(), tlsConfig.CipherSuites)
	})

	t.Run("the tls section curvePreferences overrides only the curves", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()
		optionsMap := map[interface{}]interface{}{
			"tls": map[interface{}]interface{}{"curvePreferences": []interface{}{testCurveName}},
		}

		server, err := newTlsTestServer(optionsMap)

		req.NoError(err)
		tlsConfig := server.HttpServers[0].TLSConfig
		req.Equal(uint16(gotls.VersionTLS12), tlsConfig.MinVersion)
		req.Equal(uint16(gotls.VersionTLS13), tlsConfig.MaxVersion)
		req.Equal([]gotls.CurveID{gotls.X25519}, tlsConfig.CurvePreferences)
		req.Equal(tlz.GetCipherSuites(), tlsConfig.CipherSuites)
	})

	t.Run("the tls section cipherSuites overrides only the cipher suites", func(t *testing.T) {
		req := require.New(t)
		defer resetTlzConfig()
		optionsMap := map[interface{}]interface{}{
			"tls": map[interface{}]interface{}{"cipherSuites": []interface{}{testCipherName}},
		}

		server, err := newTlsTestServer(optionsMap)

		req.NoError(err)
		tlsConfig := server.HttpServers[0].TLSConfig
		req.Equal(uint16(gotls.VersionTLS12), tlsConfig.MinVersion)
		req.Equal(uint16(gotls.VersionTLS13), tlsConfig.MaxVersion)
		req.Empty(tlsConfig.CurvePreferences)
		req.Equal([]uint16{gotls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384}, tlsConfig.CipherSuites)
	})
}
