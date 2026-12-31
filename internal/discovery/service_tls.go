package discovery

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"fmt"
	"net/http"
	"strings"
)

var (
	serviceSRVNameOID        = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 8, 7}
	serviceSubjectAltNameOID = asn1.ObjectIdentifier{2, 5, 29, 17}
)

func configureServiceTLS(transport *http.Transport, endpoint ServiceEndpoint, domain string) error {
	config := &tls.Config{}
	if transport.TLSClientConfig != nil {
		config = transport.TLSClientConfig.Clone()
	}
	roots := config.RootCAs
	if roots == nil {
		var err error
		roots, err = x509.SystemCertPool()
		if err != nil {
			return fmt.Errorf("load system certificate roots: %w", err)
		}
	}
	previous := config.VerifyConnection
	config.RootCAs = roots
	config.ServerName = strings.TrimSuffix(endpoint.Target, ".")
	config.InsecureSkipVerify = true
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if err := verifyServiceConnection(state, endpoint, domain, roots); err != nil {
			return err
		}
		if previous != nil {
			return previous(state)
		}
		return nil
	}
	transport.TLSClientConfig = config
	return nil
}

func verifyServiceConnection(state tls.ConnectionState, endpoint ServiceEndpoint, domain string, roots *x509.CertPool) error {
	if len(state.PeerCertificates) == 0 {
		return fmt.Errorf("service certificate is missing")
	}
	leaf := state.PeerCertificates[0]
	intermediates := x509.NewCertPool()
	for _, certificate := range state.PeerCertificates[1:] {
		intermediates.AddCert(certificate)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: intermediates,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		return fmt.Errorf("service certificate chain verification failed: %w", err)
	}
	return verifyServiceIdentity(leaf, endpoint, domain)
}

func verifyServiceIdentity(certificate *x509.Certificate, endpoint ServiceEndpoint, domain string) error {
	identifiers, err := serviceSRVIdentifiers(certificate)
	if err != nil {
		return err
	}
	source := strings.TrimSuffix(domain, ".")
	target := strings.TrimSuffix(endpoint.Target, ".")
	reference := "_" + endpoint.Service + "." + source
	if !strings.EqualFold(target, source) {
		for _, identifier := range identifiers {
			if strings.EqualFold(identifier, reference) {
				return nil
			}
		}
		return fmt.Errorf("service certificate SRV identity mismatch")
	}
	if len(identifiers) != 0 {
		for _, identifier := range identifiers {
			if strings.EqualFold(identifier, reference) {
				return nil
			}
		}
		return fmt.Errorf("service certificate SRV identity mismatch")
	}
	if err := certificate.VerifyHostname(source); err != nil {
		return fmt.Errorf("service certificate DNS identity mismatch: %w", err)
	}
	return nil
}

func serviceSRVIdentifiers(certificate *x509.Certificate) ([]string, error) {
	var identifiers []string
	for _, extension := range certificate.Extensions {
		if !extension.Id.Equal(serviceSubjectAltNameOID) {
			continue
		}
		var raw asn1.RawValue
		rest, err := asn1.Unmarshal(extension.Value, &raw)
		if err != nil || len(rest) != 0 || raw.Class != 0 || raw.Tag != 16 {
			return nil, fmt.Errorf("invalid subjectAltName extension")
		}
		contents := raw.Bytes
		for len(contents) != 0 {
			var general asn1.RawValue
			contents, err = asn1.Unmarshal(contents, &general)
			if err != nil {
				return nil, fmt.Errorf("invalid subjectAltName general name")
			}
			if general.Class != 2 || general.Tag != 0 {
				continue
			}
			identifier, matched, err := parseServiceSRVName(general)
			if err != nil {
				return nil, err
			}
			if matched {
				identifiers = append(identifiers, identifier)
			}
		}
	}
	return identifiers, nil
}

func parseServiceSRVName(general asn1.RawValue) (string, bool, error) {
	var raw asn1.RawValue
	rest, err := asn1.Unmarshal(general.Bytes, &raw)
	if err != nil || len(rest) != 0 || raw.Class != 0 || raw.Tag != 16 {
		return "", false, fmt.Errorf("invalid SRV otherName")
	}
	contents := raw.Bytes
	var oidRaw asn1.RawValue
	contents, err = asn1.Unmarshal(contents, &oidRaw)
	if err != nil {
		return "", false, fmt.Errorf("invalid SRV otherName OID")
	}
	var oid asn1.ObjectIdentifier
	if rest, err = asn1.Unmarshal(oidRaw.FullBytes, &oid); err != nil || len(rest) != 0 {
		return "", false, fmt.Errorf("invalid SRV otherName OID")
	}
	if !oid.Equal(serviceSRVNameOID) {
		return "", false, nil
	}
	var value asn1.RawValue
	contents, err = asn1.Unmarshal(contents, &value)
	if err != nil || len(contents) != 0 || value.Class != 2 || value.Tag != 0 {
		return "", false, fmt.Errorf("invalid SRV otherName value")
	}
	var ia5 asn1.RawValue
	rest, err = asn1.Unmarshal(value.Bytes, &ia5)
	if err != nil || len(rest) != 0 || ia5.Class != 0 || ia5.Tag != 22 {
		return "", false, fmt.Errorf("invalid SRVName string")
	}
	for _, value := range ia5.Bytes {
		if value > 127 {
			return "", false, fmt.Errorf("invalid SRVName character")
		}
	}
	return string(ia5.Bytes), true, nil
}
