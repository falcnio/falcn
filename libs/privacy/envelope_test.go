package privacy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestEncryptedEnvelopeClosedJSON(t *testing.T) {
	broker, _, binding, identity := fixture(t)
	encoded, _ := json.Marshal(protect(t, broker, binding, identity))
	for _, name := range []string{"unknown", "key", "alias", "duplicate", "null", "missing", "version", "algorithm", "scope", "subject", "key_ref", "short", "large", "base64", "base64_whitespace", "trailing", "oversized"} {
		t.Run(name, func(t *testing.T) {
			var wire map[string]any
			_ = json.Unmarshal(encoded, &wire)
			switch name {
			case "unknown":
				wire["owner_id"] = "PRIVATE_SYNTHETIC"
			case "key":
				wire["wrapped_key"] = "PRIVATE_SYNTHETIC"
			case "alias":
				wire["Subject_ID"] = wire["subject_id"]
				delete(wire, "subject_id")
			case "null":
				wire["key_ref"] = nil
			case "missing":
				delete(wire, "scope")
			case "version":
				wire["schema_version"] = 2
			case "algorithm":
				wire["algorithm"] = "AES-CBC"
			case "scope":
				wire["scope"] = "PRIVATE_SYNTHETIC\n"
			case "subject":
				wire["subject_id"] = "9007199254740993"
			case "key_ref":
				wire["key_ref"] = "https://example.test/key"
			case "short":
				wire["ciphertext"] = base64.StdEncoding.EncodeToString(make([]byte, 28))
			case "large":
				wire["ciphertext"] = base64.StdEncoding.EncodeToString(make([]byte, maxCiphertextBytes+1))
			case "base64":
				wire["ciphertext"] = "not_base64"
			case "base64_whitespace":
				wire["ciphertext"] = wire["ciphertext"].(string) + "\n"
			}
			data, _ := json.Marshal(wire)
			switch name {
			case "duplicate":
				data = []byte(strings.Replace(string(data), `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1))
			case "trailing":
				data = append(data, []byte(" {}")...)
			case "oversized":
				data = append(data, []byte(strings.Repeat(" ", MaxEnvelopeBytes))...)
			}
			if _, err := ParseEnvelope(data); err == nil {
				t.Fatal("invalid/private storage JSON was accepted")
			}
		})
	}
}

func TestOwnerViewClosedJSONAndNullSemantics(t *testing.T) {
	for _, state := range []string{"redacted", "unavailable"} {
		data := []byte(`{"state":"` + state + `","peer_kind":null,"peer_id":null,"display_name":null}`)
		var view OwnerView
		if json.Unmarshal(data, &view) != nil || view.Validate() != nil {
			t.Fatal("valid unavailable/redacted view rejected")
		}
	}
	for _, data := range []string{
		`{"state":"redacted","peer_kind":null,"peer_id":"1","display_name":null}`,
		`{"state":"unavailable","peer_kind":null,"peer_id":null,"display_name":"PRIVATE_SYNTHETIC"}`,
		`{"state":"available","peer_kind":null,"peer_id":null,"display_name":null}`,
		`{"state":"available","peer_kind":"user","peer_id":9007199254740993,"display_name":null}`,
		`{"state":"redacted","peer_kind":null,"peer_id":null}`,
		`{"state":"redacted","peer_kind":null,"peer_id":null,"display_name":null,"owner_wallet":"PRIVATE_SYNTHETIC"}`,
		`{"state":"redacted","State":"available","peer_kind":null,"peer_id":null,"display_name":null}`,
		`{"state":"redacted","state":"available","peer_kind":null,"peer_id":null,"display_name":null}`,
	} {
		var view OwnerView
		if json.Unmarshal([]byte(data), &view) == nil {
			t.Fatal("invalid plaintext projection accepted")
		}
	}
	id := "1"
	if _, err := json.Marshal(OwnerView{State: "redacted", PeerID: &id}); err == nil {
		t.Fatal("invalid constructed view leaked a plaintext ID")
	}
}

func TestValidEscapedNamesAreProtectableAndDecodedPayloadRemainsClosed(t *testing.T) {
	broker, store, binding, _ := fixture(t)
	name := strings.Repeat("<", 256)
	identity, _ := NewOwnerIdentity("channel", "9223372036854775807", &name)
	envelope := protect(t, broker, binding, identity)
	data, _ := json.Marshal(envelope)
	if len(data) > MaxEnvelopeBytes {
		t.Fatal("valid identity exceeded storage boundary")
	}
	var restored Envelope
	if json.Unmarshal(data, &restored) != nil {
		t.Fatal("valid escaped name could not replay")
	}
	view, err := broker.ProjectOwner(context.Background(), binding, restored, RevealApprovedPublic)
	if err != nil || view.DisplayName == nil || *view.DisplayName != name {
		t.Fatal("valid escaped name was corrupted")
	}
	material := store.keys[binding][envelope.keyRef]
	aead, _ := randomGCM(material)
	for _, payload := range [][]byte{
		[]byte(`{"schema_version":1,"kind":"telegram_public_owner","peer_kind":"user","peer_id":"1","display_name":null,"bidder":"PRIVATE_SYNTHETIC"}`),
		[]byte(`{"schema_version":1,"kind":"telegram_public_owner","peer_kind":"user","peer_id":"1","peer_id":"2","display_name":null}`),
		[]byte(`{"schema_version":1,"kind":"telegram_public_owner","peer_kind":"user","peer_id":null,"display_name":null}`),
	} {
		changed := envelope
		changed.ciphertext = aead.Seal(nil, nil, payload, changed.aad())
		view, err := broker.ProjectOwner(context.Background(), binding, changed, RevealApprovedPublic)
		if err != nil || view.State != "unavailable" || view.PeerID != nil {
			t.Fatal("authenticated but untyped/private payload was exposed")
		}
	}
}

func TestStructuralFixtureIsNotAuthenticityOrLiveDataEvidence(t *testing.T) {
	data, err := os.ReadFile("../../tests/fixtures/privacy/structural-envelope.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope Envelope
	if json.Unmarshal(data, &envelope) != nil {
		t.Fatal("structural contract fixture is invalid")
	}
	broker, _, _, _ := fixture(t)
	view, err := broker.ProjectOwner(context.Background(), envelope.binding, envelope, RevealApprovedPublic)
	if err != nil || view.State != "unavailable" {
		t.Fatal("structural fixture was mistaken for authentic identity data")
	}
}

func FuzzEncryptedEnvelopeJSON(f *testing.F) {
	broker, _, binding, identity := fixture(f)
	data, _ := json.Marshal(protect(f, broker, binding, identity))
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		if value, err := ParseEnvelope(data); err == nil {
			encoded, err := json.Marshal(value)
			var restored Envelope
			if value.validate() != nil || err != nil || len(encoded) > MaxEnvelopeBytes || json.Unmarshal(encoded, &restored) != nil {
				t.Fatal("accepted storage envelope cannot safely round trip")
			}
		}
	})
}
