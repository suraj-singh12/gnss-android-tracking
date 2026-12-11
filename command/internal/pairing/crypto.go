// Package pairing adapts RFC 9807 OPAQUE to the one-time GNSS enrolment flow.
// It is shared by Command and the Android client binding.
package pairing

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha512"
	"errors"
	"strings"

	"github.com/bytemare/opaque"
)

const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
const protocol = "gnss-pair-v1"

var ErrAuthentication = errors.New("pairing authentication failed")

func Code() string {
	var code [8]byte
	for i := range code {
		var b [1]byte
		for {
			rand.Read(b[:])
			if int(b[0]) < 256-256%len(codeAlphabet) {
				code[i] = codeAlphabet[int(b[0])%len(codeAlphabet)]
				break
			}
		}
	}
	return string(code[:])
}

func NormalizeCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 8 {
		return ""
	}
	for _, c := range code {
		if !strings.ContainsRune(codeAlphabet, c) {
			return ""
		}
	}
	return code
}

func config(authority, session string) *opaque.Configuration {
	cfg := opaque.DefaultConfiguration()
	cfg.Context = []byte(protocol + "\n" + authority + "\n" + session)
	return cfg
}

type Offer struct {
	server *opaque.Server
	record *opaque.ClientRecord
}

type Challenge struct {
	server *opaque.Server
	output *opaque.ServerOutput
}

func Register(authority, session, code string) (*Offer, error) {
	if NormalizeCode(code) != code || code == "" {
		return nil, ErrAuthentication
	}
	cfg := config(authority, session)
	server, err := cfg.Server()
	if err != nil {
		return nil, err
	}
	private, public := cfg.KeyGen()
	if err := server.SetKeyMaterial(&opaque.ServerKeyMaterial{
		Identity: []byte(authority), PrivateKey: private, PublicKeyBytes: public.Encode(),
		OPRFGlobalSeed: cfg.GenerateOPRFSeed(),
	}); err != nil {
		return nil, err
	}
	client, err := cfg.Client()
	if err != nil {
		return nil, err
	}
	defer client.ClearState()
	req, err := client.RegistrationInit([]byte(code))
	if err != nil {
		return nil, err
	}
	identifier := opaque.RandomBytes(32)
	response, err := server.RegistrationResponse(req, identifier, nil)
	if err != nil {
		return nil, err
	}
	record, export, err := client.RegistrationFinalize(response, []byte(session), []byte(authority))
	clear(export)
	if err != nil {
		return nil, err
	}
	return &Offer{server, &opaque.ClientRecord{
		CredentialIdentifier: identifier, ClientIdentity: []byte(session), RegistrationRecord: record,
	}}, nil
}

func (o *Offer) Start(ke1 []byte) (*Challenge, []byte, error) {
	request, err := o.server.Deserialize.KE1(ke1)
	if err != nil {
		return nil, nil, ErrAuthentication
	}
	response, output, err := o.server.GenerateKE2(request, o.record)
	if err != nil {
		return nil, nil, ErrAuthentication
	}
	return &Challenge{o.server, output}, response.Serialize(), nil
}

func (h *Challenge) Clear() {
	clear(h.output.ClientMAC)
	clear(h.output.SessionSecret)
}

func (h *Challenge) Finish(ke3 []byte) ([]byte, error) {
	defer h.Clear()
	response, err := h.server.Deserialize.KE3(ke3)
	if err != nil || h.server.LoginFinish(response, h.output.ClientMAC) != nil {
		return nil, ErrAuthentication
	}
	return append([]byte(nil), h.output.SessionSecret...), nil
}

type Client struct {
	client             *opaque.Client
	authority, session string
}

func Start(authority, session, code string) (*Client, []byte, error) {
	code = NormalizeCode(code)
	if code == "" {
		return nil, nil, ErrAuthentication
	}
	client, err := config(authority, session).Client()
	if err != nil {
		return nil, nil, err
	}
	start, err := client.GenerateKE1([]byte(code))
	if err != nil {
		client.ClearState()
		return nil, nil, err
	}
	return &Client{client, authority, session}, start.Serialize(), nil
}

func (c *Client) Clear() { c.client.ClearState() }

func (c *Client) Finish(ke2 []byte) ([]byte, []byte, error) {
	defer c.Clear()
	response, err := c.client.Deserialize.KE2(ke2)
	if err != nil {
		return nil, nil, ErrAuthentication
	}
	answer, secret, export, err := c.client.GenerateKE3(response, []byte(c.session), []byte(c.authority))
	clear(export)
	if err != nil {
		return nil, nil, ErrAuthentication
	}
	return answer.Serialize(), secret, nil
}

// Channel labels identify sequence and direction. Each message kind gets its
// own HKDF domain and generates an independent 96-bit AES-GCM nonce.
const (
	Claim   = "phone/1/claim"
	Grant   = "command/1/grant"
	Commit  = "phone/2/commit"
	Receipt = "command/2/receipt"
)

func packet(key []byte, authority, session, device, generation, label string) (cipher.AEAD, []byte, error) {
	switch label {
	case Claim, Grant:
		if len(key) != 64 {
			return nil, nil, ErrAuthentication
		}
	case Commit, Receipt:
		if len(key) != 32 {
			return nil, nil, ErrAuthentication
		}
	default:
		return nil, nil, ErrAuthentication
	}
	fields := []string{protocol, authority, session, device, generation, label}
	for _, field := range fields {
		if strings.ContainsAny(field, "\r\n") || len(field) > 64 {
			return nil, nil, ErrAuthentication
		}
	}
	aad := strings.Join(fields, "\n")
	derived, err := hkdf.Key(sha512.New, key, nil, aad, 32)
	if err != nil {
		return nil, nil, err
	}
	defer clear(derived)
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return aead, []byte(aad), err
}

func Seal(key []byte, authority, session, device, generation, label string, data []byte) ([]byte, error) {
	aead, aad, err := packet(key, authority, session, device, generation, label)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, data, aad), nil
}

func Open(key []byte, authority, session, device, generation, label string, data []byte) ([]byte, error) {
	aead, aad, err := packet(key, authority, session, device, generation, label)
	if err != nil {
		return nil, err
	}
	cleartext, err := aead.Open(nil, nil, data, aad)
	if err != nil {
		return nil, ErrAuthentication
	}
	return cleartext, nil
}
