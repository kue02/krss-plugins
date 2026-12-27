// 给 registry 平台签名：从 stdin 读取 JSON 字符串数组（规范串），输出 base64url(Ed25519 签名) 数组。
// 私钥只从环境变量 KRSS_PLUGIN_SIGNING_PRIVATE_KEY 读取（GitHub Actions Secret），绝不写入文件或日志。
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func main() {
	seedEnc := strings.TrimSpace(os.Getenv("KRSS_PLUGIN_SIGNING_PRIVATE_KEY"))
	if seedEnc == "" {
		fmt.Fprintln(os.Stderr, "missing KRSS_PLUGIN_SIGNING_PRIVATE_KEY")
		os.Exit(2)
	}
	seed, err := base64.RawURLEncoding.DecodeString(seedEnc)
	if err != nil {
		seed, err = base64.StdEncoding.DecodeString(seedEnc)
	}
	if err != nil || len(seed) != ed25519.SeedSize {
		fmt.Fprintln(os.Stderr, "invalid Ed25519 private key seed")
		os.Exit(2)
	}
	var messages []string
	if err := json.NewDecoder(os.Stdin).Decode(&messages); err != nil {
		fmt.Fprintln(os.Stderr, "decode messages:", err)
		os.Exit(2)
	}
	key := ed25519.NewKeyFromSeed(seed)
	sigs := make([]string, len(messages))
	for i, msg := range messages {
		sigs[i] = base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(msg)))
	}
	_ = json.NewEncoder(os.Stdout).Encode(sigs)
}
