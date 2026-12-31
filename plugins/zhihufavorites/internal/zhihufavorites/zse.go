package zhihufavorites

import (
	"crypto/md5"
	"encoding/hex"
	"strings"
)

// 知乎 x-zse-96 签名（ZseSigner 字节级实现，与插件旧 ui/app.js 的 ZHIHU ZSE CRYPTO 段、
// 宿主 backend/internal/service/zhihu_zse.go 一一对应，逐字节一致）。
//
// 签名口径：
//
//	signSource = "101_3_3.0+" + pathname + "+" + d_c0
//	x-zse-96   = "2.0_" + encryptZseV4(md5LowerHex(signSource), 210)
//	pathname   = 去掉 "//" 及其前、再去掉首个 host 段（含 query 的全路径）。
const zhihuZSE93 = "101_3_3.0"

var zhihuZK = [32]uint32{
	1170614578, 1024848638, 1413669199, 3951632832, 3528873006, 2921909214,
	4151847688, 3997739139, 1933479194, 3323781115, 3888513386, 460404854,
	3747539722, 2403641034, 2615871395, 2119585428, 2265697227, 2035090028,
	2773447226, 4289380121, 4217216195, 2200601443, 3051914490, 1579901135,
	1321810770, 456816404, 2903323407, 4065664991, 330002838, 3506006750,
	363569021, 2347096187,
}

var zhihuZB = [256]byte{
	20, 223, 245, 7, 248, 2, 194, 209, 87, 6, 227, 253, 240, 128, 222, 91, 237,
	9, 125, 157, 230, 93, 252, 205, 90, 79, 144, 199, 159, 197, 186, 167, 39,
	37, 156, 198, 38, 42, 43, 168, 217, 153, 15, 103, 80, 189, 71, 191, 97, 84,
	247, 95, 36, 69, 14, 35, 12, 171, 28, 114, 178, 148, 86, 182, 32, 83, 158,
	109, 22, 255, 94, 238, 151, 85, 77, 124, 254, 18, 4, 26, 123, 176, 232,
	193, 131, 172, 143, 142, 150, 30, 10, 146, 162, 62, 224, 218, 196, 229, 1,
	192, 213, 27, 110, 56, 231, 180, 138, 107, 242, 187, 54, 120, 19, 44, 117,
	228, 215, 203, 53, 239, 251, 127, 81, 11, 133, 96, 204, 132, 41, 115, 73,
	55, 249, 147, 102, 48, 122, 145, 106, 118, 74, 190, 29, 16, 174, 5, 177,
	129, 63, 113, 99, 31, 161, 76, 246, 34, 211, 13, 60, 68, 207, 160, 65, 111,
	82, 165, 67, 169, 225, 57, 112, 244, 155, 51, 236, 200, 233, 58, 61, 47,
	100, 137, 185, 64, 17, 70, 234, 163, 219, 108, 170, 166, 59, 149, 52, 105,
	24, 212, 78, 173, 45, 0, 116, 226, 119, 136, 206, 135, 175, 195, 25, 92,
	121, 208, 126, 139, 3, 75, 141, 21, 130, 98, 241, 40, 154, 66, 184, 49,
	181, 46, 243, 88, 101, 183, 8, 23, 72, 188, 104, 179, 210, 134, 250, 201,
	164, 89, 216, 202, 220, 50, 221, 152, 140, 33, 235, 214,
}

const zhihuAlphabet = "6fpLRqJO8M/c3jnYxFkUVC4ZIG12SiH=5v0mXDazWBTsuw7QetbKdoPyAl+hN9rgE"

var zhihuKey16 = []byte("059053f7d15e01d7")

func zhihuRotl(x uint32, n uint) uint32 {
	return (x << n) | (x >> (32 - n))
}

func zhihuGTransform(tt uint32) uint32 {
	te0 := (tt >> 24) & 0xff
	te1 := (tt >> 16) & 0xff
	te2 := (tt >> 8) & 0xff
	te3 := tt & 0xff
	ti := (uint32(zhihuZB[te0]) & 0xff) << 24
	ti |= (uint32(zhihuZB[te1]) & 0xff) << 16
	ti |= (uint32(zhihuZB[te2]) & 0xff) << 8
	ti |= uint32(zhihuZB[te3]) & 0xff
	return ti ^ zhihuRotl(ti, 2) ^ zhihuRotl(ti, 10) ^ zhihuRotl(ti, 18) ^ zhihuRotl(ti, 24)
}

func zhihuReadU32BE(b []byte, o int) uint32 {
	return uint32(b[o])<<24 | uint32(b[o+1])<<16 | uint32(b[o+2])<<8 | uint32(b[o+3])
}

func zhihuRBlock(input []byte) []byte {
	var tr [36]uint32
	tr[0] = zhihuReadU32BE(input, 0)
	tr[1] = zhihuReadU32BE(input, 4)
	tr[2] = zhihuReadU32BE(input, 8)
	tr[3] = zhihuReadU32BE(input, 12)
	for i := 0; i < 32; i++ {
		ta := zhihuGTransform(tr[i+1] ^ tr[i+2] ^ tr[i+3] ^ zhihuZK[i])
		tr[i+4] = tr[i] ^ ta
	}
	out := make([]byte, 16)
	write := func(v uint32, o int) {
		out[o] = byte(v >> 24)
		out[o+1] = byte(v >> 16)
		out[o+2] = byte(v >> 8)
		out[o+3] = byte(v)
	}
	write(tr[35], 0)
	write(tr[34], 4)
	write(tr[33], 8)
	write(tr[32], 12)
	return out
}

func zhihuXBlocks(data, iv0 []byte) []byte {
	iv := append([]byte(nil), iv0...)
	out := make([]byte, 0, len(data))
	for off := 0; off < len(data); off += 16 {
		mixed := make([]byte, 16)
		for i := 0; i < 16; i++ {
			mixed[i] = data[off+i] ^ iv[i]
		}
		iv = zhihuRBlock(mixed)
		out = append(out, iv...)
	}
	return out
}

func zhihuCustomEncode(bytesIn []byte) string {
	bytes := append([]byte(nil), bytesIn...)
	for len(bytes)%3 != 0 {
		bytes = append(bytes, 0)
	}
	var out strings.Builder
	idx := 0
	for p := len(bytes) - 1; p >= 0; p -= 3 {
		v := uint32(0)
		maskAt := func() uint32 {
			// 与插件 JS 一致：先用当前 idx 取掩码字节，再递增（JS 在两次取值之间 idx += 1）。
			m := (uint32(58) >> (8 * (uint32(idx) % 4))) & 0xff
			idx++
			return m
		}
		v |= uint32(bytes[p]) ^ maskAt()
		v |= (uint32(bytes[p-1]) ^ maskAt()) << 8
		v |= (uint32(bytes[p-2]) ^ maskAt()) << 16
		out.WriteByte(zhihuAlphabet[v&63])
		out.WriteByte(zhihuAlphabet[(v>>6)&63])
		out.WriteByte(zhihuAlphabet[(v>>12)&63])
		out.WriteByte(zhihuAlphabet[(v>>18)&63])
	}
	return out.String()
}

func zhihuEncryptZSE(input string) string {
	plain := []byte{210, 0}
	plain = append(plain, []byte(input)...)
	pad := 16 - (len(plain) % 16)
	for k := 0; k < pad; k++ {
		plain = append(plain, byte(pad))
	}
	first := make([]byte, 16)
	for i := 0; i < 16; i++ {
		first[i] = plain[i] ^ zhihuKey16[i] ^ 42
	}
	c0 := zhihuRBlock(first)
	cipher := append([]byte(nil), c0...)
	if len(plain) > 16 {
		cipher = append(cipher, zhihuXBlocks(plain[16:], c0)...)
	}
	return zhihuCustomEncode(cipher)
}

func zhihuZSEPathname(fullURL string) string {
	s := fullURL
	rest := s
	if i := strings.Index(s, "//"); i >= 0 {
		rest = s[i+2:]
	}
	parts := strings.Split(rest, "/")
	return "/" + strings.Join(parts[1:], "/")
}

// zhihuCreateZSE96 按完整请求 URL 与 Cookie 里的 d_c0 生成 x-zse-96 头。
func zhihuCreateZSE96(fullURL, dc0 string) string {
	pathname := zhihuZSEPathname(fullURL)
	signSource := zhihuZSE93 + "+" + pathname + "+" + dc0
	sum := md5.Sum([]byte(signSource))
	return "2.0_" + zhihuEncryptZSE(hex.EncodeToString(sum[:]))
}
