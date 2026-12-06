package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed update-trust-roots.json
var embeddedTrustRootsJSON []byte

const (
	signedManifestSchema  = "u60_signed_channel_manifest.v1"
	channelManifestSchema = "u60_channel_manifest.v1"
	trustRootsSchema      = "u60_update_trust_roots.v1"
	qualificationSchema   = "u60.device-release-qualification.v1"
	manifestSignDomain    = "u60-channel-manifest-v1:"
	defaultTrustRootKeyID = "u60-release-root-2026-v1"
)

var (
	safeSlotVerRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
	hex40Re       = regexp.MustCompile(`^[0-9a-f]{40}$`)
	hex64Re       = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type TrustKey struct {
	KeyID     string `json:"key_id"`
	Algorithm string `json:"algorithm"`
	PublicKey string `json:"public_key"`
	Revoked   bool   `json:"revoked,omitempty"`
}

type TrustRootsFile struct {
	Schema string     `json:"schema"`
	Keys   []TrustKey `json:"keys"`
}

type PrivateSigningKeyFile struct {
	KeyID      string `json:"key_id"`
	Algorithm  string `json:"algorithm"`
	PrivateKey string `json:"private_key"`
	PublicKey  string `json:"public_key"`
}

type SignedChannelManifest struct {
	Schema        string          `json:"schema"`
	KeyID         string          `json:"key_id"`
	Algorithm     string          `json:"algorithm"`
	PayloadSHA256 string          `json:"payload_sha256"`
	Signature     string          `json:"signature"`
	Payload       json.RawMessage `json:"payload"`
}

type FirmwareTarget struct {
	FirmwareVersion string `json:"firmware_version"`
	Kernel          string `json:"kernel"`
}

type BootShimSpec struct {
	ABI             int    `json:"abi"`
	BootFingerprint string `json:"boot_fingerprint"`
}

type CompanionSpec struct {
	Version             string   `json:"version"`
	ReleaseTag          string   `json:"release_tag"`
	MinBootABI          int      `json:"min_boot_abi"`
	ArchivePath         string   `json:"archive_path"`
	FallbackURLs        []string `json:"fallback_urls,omitempty"`
	SizeBytes           int64    `json:"size_bytes"`
	SHA256              string   `json:"sha256"`
	SourceCommit        string   `json:"source_commit,omitempty"`
	SourceTree          string   `json:"source_tree,omitempty"`
	PublicArchiveSHA256 string   `json:"public_archive_sha256,omitempty"`
	Notes               string   `json:"notes,omitempty"`
}

type EngineSpec struct {
	Version      string   `json:"version"`
	Format       string   `json:"format"`
	Binaries     []string `json:"binaries"`
	ArchivePath  string   `json:"archive_path"`
	FallbackURLs []string `json:"fallback_urls,omitempty"`
	SizeBytes    int64    `json:"size_bytes"`
	SHA256       string   `json:"sha256"`
}

type RuleItemSpec struct {
	FileName     string   `json:"file_name"`
	ProviderName string   `json:"provider_name"`
	ArchivePath  string   `json:"archive_path"`
	FallbackURLs []string `json:"fallback_urls,omitempty"`
	SizeBytes    int64    `json:"size_bytes"`
	SHA256       string   `json:"sha256"`
}

type RulesBundleSpec struct {
	BundleVersion string                  `json:"bundle_version"`
	Items         map[string]RuleItemSpec `json:"items"`
}

type ChannelManifestPayload struct {
	Schema             string                    `json:"schema"`
	Channel            string                    `json:"channel"`
	SnapshotID         string                    `json:"snapshot_id"`
	PublishedAt        string                    `json:"published_at"`
	PromotedFrom       string                    `json:"promoted_from,omitempty"`
	MinBootABI         int                       `json:"min_boot_abi"`
	SupportedFirmwares map[string]FirmwareTarget `json:"supported_firmwares"`
	BootShim           BootShimSpec              `json:"boot_shim"`
	Companion          CompanionSpec             `json:"companion"`
	Engines            map[string]EngineSpec     `json:"engines"`
	Rules              RulesBundleSpec           `json:"rules"`
}

type DeviceUpdateEnv struct {
	Variant         string
	FirmwareVersion string
	Kernel          string
	BootABI         int
	BootFingerprint string
	LinkType        string
	Metered         bool
	FreeBytes       int64
}

// canonicalJSONBytes parses arbitrary JSON with UseNumber and emits compact,
// recursively key-sorted UTF-8 JSON without HTML escaping.
func canonicalJSONBytes(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, errors.New("JSON 解析失败")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, errors.New("不支持多段 JSON")
	}
	var buf bytes.Buffer
	if err := writeCanonicalValue(&buf, val); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeCanonicalValue(buf *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case json.Number:
		buf.WriteString(x.String())
	case string:
		var sb bytes.Buffer
		enc := json.NewEncoder(&sb)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(x); err != nil {
			return err
		}
		b := sb.Bytes()
		if len(b) > 0 && b[len(b)-1] == '\n' {
			b = b[:len(b)-1]
		}
		buf.Write(b)
	case []any:
		buf.WriteByte('[')
		for i, elem := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalValue(buf, elem); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalValue(buf, k); err != nil {
				return err
			}
			buf.WriteByte(':')
			if err := writeCanonicalValue(buf, x[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return errors.New("不支持的 JSON 值类型")
	}
	return nil
}

func parseAndValidatePayload(raw []byte) (*ChannelManifestPayload, []byte, error) {
	canon, err := canonicalJSONBytes(raw)
	if err != nil {
		return nil, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(canon))
	var p ChannelManifestPayload
	if err := dec.Decode(&p); err != nil {
		return nil, nil, fmt.Errorf("通道清单结构不合规: %w", err)
	}
	if p.Schema != channelManifestSchema {
		return nil, nil, errors.New("通道清单 schema 版本不受支持")
	}
	if p.Channel != "stable" && p.Channel != "canary" {
		return nil, nil, errors.New("通道名称无效")
	}
	if p.SnapshotID == "" || len(p.SnapshotID) > 96 || p.MinBootABI < 1 {
		return nil, nil, errors.New("通道快照元数据无效")
	}
	if len(p.SupportedFirmwares) == 0 {
		return nil, nil, errors.New("清单未声明受支持固件")
	}
	if !safeSlotVerRe.MatchString(p.Companion.Version) || !hex64Re.MatchString(p.Companion.SHA256) || p.Companion.SizeBytes <= 0 || !strings.HasPrefix(p.Companion.ArchivePath, "/u60/") || strings.Contains(p.Companion.ArchivePath, "..") {
		return nil, nil, errors.New("伴侣层组件声明无效")
	}
	for name, eng := range p.Engines {
		if name != "mihomo" && name != "tailscale" && name != "lpac" {
			return nil, nil, errors.New("未知核心引擎组件: " + name)
		}
		if !safeSlotVerRe.MatchString(eng.Version) || !hex64Re.MatchString(eng.SHA256) || eng.SizeBytes <= 0 || len(eng.Binaries) == 0 || !strings.HasPrefix(eng.ArchivePath, "/u60/") || strings.Contains(eng.ArchivePath, "..") {
			return nil, nil, errors.New("引擎组件声明无效: " + name)
		}
	}
	if !safeSlotVerRe.MatchString(p.Rules.BundleVersion) || len(p.Rules.Items) == 0 {
		return nil, nil, errors.New("规则包声明无效")
	}
	for k, item := range p.Rules.Items {
		if k == "" || !strings.HasSuffix(item.FileName, ".mrs") || strings.Contains(item.FileName, "/") || strings.Contains(item.FileName, "..") || !hex64Re.MatchString(item.SHA256) || item.SizeBytes <= 0 || !strings.HasPrefix(item.ArchivePath, "/u60/") || strings.Contains(item.ArchivePath, "..") {
			return nil, nil, errors.New("规则项声明无效: " + k)
		}
	}
	return &p, canon, nil
}

func verifySignedManifest(raw []byte, roots TrustRootsFile) (*SignedChannelManifest, *ChannelManifestPayload, error) {
	if len(raw) > 512*1024 {
		return nil, nil, errors.New("通道清单体积超出上限")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	var env SignedChannelManifest
	if err := dec.Decode(&env); err != nil {
		return nil, nil, errors.New("签名清单外层格式无效")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, nil, errors.New("签名清单包含多余数据")
	}
	if env.Schema != signedManifestSchema || env.Algorithm != "ed25519" {
		return nil, nil, errors.New("不支持的签名清单协议或算法")
	}
	var pub ed25519.PublicKey
	for _, k := range roots.Keys {
		if k.KeyID == env.KeyID && k.Algorithm == "ed25519" {
			if k.Revoked {
				return nil, nil, errors.New("签名密钥已被吊销: " + env.KeyID)
			}
			b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(k.PublicKey))
			if err != nil || len(b) != ed25519.PublicKeySize {
				return nil, nil, errors.New("内置信任根公钥格式损坏")
			}
			pub = ed25519.PublicKey(b)
			break
		}
	}
	if len(pub) == 0 {
		return nil, nil, errors.New("未知的清单签名密钥 ID: " + env.KeyID)
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, nil, errors.New("清单签名编码无效")
	}
	payload, canon, err := parseAndValidatePayload(env.Payload)
	if err != nil {
		return nil, nil, err
	}
	if sha(canon) != env.PayloadSHA256 {
		return nil, nil, errors.New("清单载荷摘要不匹配")
	}
	msg := make([]byte, 0, len(manifestSignDomain)+len(canon))
	msg = append(msg, manifestSignDomain...)
	msg = append(msg, canon...)
	if !ed25519.Verify(pub, msg, sig) {
		return nil, nil, errors.New("通道清单 Ed25519 验签失败")
	}
	return &env, payload, nil
}

func signManifestPayload(rawPayload []byte, privKey PrivateSigningKeyFile) ([]byte, error) {
	if privKey.KeyID == "" || privKey.Algorithm != "ed25519" {
		return nil, errors.New("私钥元数据无效")
	}
	privBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privKey.PrivateKey))
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return nil, errors.New("Ed25519 私钥长度或编码无效")
	}
	_, canon, err := parseAndValidatePayload(rawPayload)
	if err != nil {
		return nil, err
	}
	msg := make([]byte, 0, len(manifestSignDomain)+len(canon))
	msg = append(msg, manifestSignDomain...)
	msg = append(msg, canon...)
	sig := ed25519.Sign(ed25519.PrivateKey(privBytes), msg)
	env := SignedChannelManifest{
		Schema:        signedManifestSchema,
		KeyID:         privKey.KeyID,
		Algorithm:     "ed25519",
		PayloadSHA256: sha(canon),
		Signature:     base64.StdEncoding.EncodeToString(sig),
		Payload:       json.RawMessage(canon),
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(env); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func checkTargetCompatibility(p *ChannelManifestPayload, env DeviceUpdateEnv) error {
	if env.Variant == "" || env.Variant == "unknown" {
		return errors.New("无法识别当前设备固件版本（仅支持验证过的 B28 / B31 固件）")
	}
	target, ok := p.SupportedFirmwares[env.Variant]
	if !ok {
		return fmt.Errorf("当前通道快照不支持固件分支 %s", env.Variant)
	}
	if env.FirmwareVersion != "" && target.FirmwareVersion != "" && env.FirmwareVersion != target.FirmwareVersion {
		return fmt.Errorf("固件内部版本号不匹配：%s != %s", env.FirmwareVersion, target.FirmwareVersion)
	}
	if env.Kernel != "" && target.Kernel != "" && env.Kernel != target.Kernel {
		return fmt.Errorf("设备内核版本不匹配：%s != %s", env.Kernel, target.Kernel)
	}
	if env.BootABI < p.MinBootABI || env.BootABI < p.Companion.MinBootABI {
		return fmt.Errorf("引导垫片 ABI 过低（当前 %d，需要 >= %d），请连接电脑执行一次引导脚本升级", env.BootABI, maxInt(p.MinBootABI, p.Companion.MinBootABI))
	}
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func runManifestTool(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: --manifest-tool {keygen|sign|verify} [flags]")
		return 2
	}
	switch args[0] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
		keyID := fs.String("key-id", defaultTrustRootKeyID, "signing key identifier")
		privOut := fs.String("private-out", "", "private key JSON output path")
		trustOut := fs.String("trust-out", "", "trust roots JSON output path")
		if err := fs.Parse(args[1:]); err != nil || *privOut == "" || *trustOut == "" {
			fmt.Fprintln(os.Stderr, "keygen requires --private-out and --trust-out")
			return 2
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		privDoc := PrivateSigningKeyFile{
			KeyID:      *keyID,
			Algorithm:  "ed25519",
			PrivateKey: base64.StdEncoding.EncodeToString(priv),
			PublicKey:  base64.StdEncoding.EncodeToString(pub),
		}
		trustDoc := TrustRootsFile{
			Schema: trustRootsSchema,
			Keys: []TrustKey{{
				KeyID:     *keyID,
				Algorithm: "ed25519",
				PublicKey: base64.StdEncoding.EncodeToString(pub),
			}},
		}
		if existingBytes, err := os.ReadFile(*trustOut); err == nil {
			var existing TrustRootsFile
			if json.Unmarshal(existingBytes, &existing) == nil && existing.Schema == trustRootsSchema {
				kept := []TrustKey{}
				for _, k := range existing.Keys {
					if k.KeyID != *keyID {
						kept = append(kept, k)
					}
				}
				trustDoc.Keys = append(kept, trustDoc.Keys[0])
			}
		}
		if err := os.MkdirAll(filepath.Dir(*privOut), 0700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.MkdirAll(filepath.Dir(*trustOut), 0755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		privJSON, _ := json.MarshalIndent(privDoc, "", "  ")
		trustJSON, _ := json.MarshalIndent(trustDoc, "", "  ")
		if err := os.WriteFile(*privOut, append(privJSON, '\n'), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(*trustOut, append(trustJSON, '\n'), 0644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0

	case "sign":
		fs := flag.NewFlagSet("sign", flag.ContinueOnError)
		privPath := fs.String("private-key", "", "private key JSON path")
		payloadPath := fs.String("payload", "", "unsigned payload JSON path")
		outPath := fs.String("out", "", "signed manifest JSON output path")
		if err := fs.Parse(args[1:]); err != nil || *privPath == "" || *payloadPath == "" || *outPath == "" {
			fmt.Fprintln(os.Stderr, "sign requires --private-key, --payload and --out")
			return 2
		}
		privBytes, err := os.ReadFile(*privPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var privDoc PrivateSigningKeyFile
		if err := json.Unmarshal(privBytes, &privDoc); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		rawPayload, err := os.ReadFile(*payloadPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		signed, err := signManifestPayload(rawPayload, privDoc)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.MkdirAll(filepath.Dir(*outPath), 0755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(*outPath, signed, 0644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0

	case "verify":
		fs := flag.NewFlagSet("verify", flag.ContinueOnError)
		trustPath := fs.String("trust-roots", "", "trust roots JSON path")
		manifestPath := fs.String("manifest", "", "signed manifest JSON path")
		variant := fs.String("variant", "", "optional B28 or B31 gate")
		kernel := fs.String("kernel", "", "optional kernel gate")
		bootABI := fs.Int("boot-abi", 1, "boot ABI")
		if err := fs.Parse(args[1:]); err != nil || *trustPath == "" || *manifestPath == "" {
			fmt.Fprintln(os.Stderr, "verify requires --trust-roots and --manifest")
			return 2
		}
		tb, err := os.ReadFile(*trustPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var tr TrustRootsFile
		if err := json.Unmarshal(tb, &tr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		mb, err := os.ReadFile(*manifestPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		_, payload, err := verifySignedManifest(mb, tr)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if *variant != "" {
			env := DeviceUpdateEnv{Variant: *variant, Kernel: *kernel, BootABI: *bootABI}
			if err := checkTargetCompatibility(payload, env); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		fmt.Printf("{\"ok\":true,\"channel\":%q,\"snapshot_id\":%q}\n", payload.Channel, payload.SnapshotID)
		return 0
	}
	fmt.Fprintln(os.Stderr, "Unknown --manifest-tool subcommand")
	return 2
}
