package bot

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
)

// WeComCrypto implements Enterprise WeChat callback signature verification and AES-256-CBC crypto.
type WeComCrypto struct {
	Token  string
	CorpID string
	AESKey []byte
}

func NewWeComCrypto(token, encodingAESKey, corpID string) (*WeComCrypto, error) {
	key, err := base64.StdEncoding.DecodeString(encodingAESKey + "=")
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid WeCom EncodingAESKey length")
	}
	return &WeComCrypto{Token: token, CorpID: corpID, AESKey: key}, nil
}

func (w *WeComCrypto) Signature(timestamp, nonce, encrypted string) string {
	parts := []string{w.Token, timestamp, nonce, encrypted}
	sort.Strings(parts)
	h := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(h[:])
}

func (w *WeComCrypto) Decrypt(encryptedBase64 string) ([]byte, error) {
	cipherText, err := base64.StdEncoding.DecodeString(encryptedBase64)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(w.AESKey)
	if err != nil {
		return nil, err
	}
	if len(cipherText) < aes.BlockSize || len(cipherText)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext block size")
	}
	plain := make([]byte, len(cipherText))
	cipher.NewCBCDecrypter(block, w.AESKey[:aes.BlockSize]).CryptBlocks(plain, cipherText)

	plain, err = pkcs7Unpad(plain, 32)
	if err != nil {
		return nil, err
	}
	if len(plain) < 20 {
		return nil, errors.New("plaintext too short")
	}
	msgLen := binary.BigEndian.Uint32(plain[16:20])
	if int(20+msgLen) > len(plain) {
		return nil, errors.New("invalid msg length")
	}
	msg := plain[20 : 20+msgLen]
	corpID := string(plain[20+msgLen:])
	if w.CorpID != "" && corpID != w.CorpID {
		return nil, errors.New("corp_id mismatch")
	}
	return msg, nil
}

func (w *WeComCrypto) Encrypt(plainMsg []byte) (string, error) {
	randomBytes := make([]byte, 16)
	_, _ = rand.Read(randomBytes)

	var buf bytes.Buffer
	buf.Write(randomBytes)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(plainMsg)))
	buf.Write(plainMsg)
	buf.WriteString(w.CorpID)

	padded := pkcs7Pad(buf.Bytes(), 32)
	block, err := aes.NewCipher(w.AESKey)
	if err != nil {
		return "", err
	}
	cipherText := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, w.AESKey[:aes.BlockSize]).CryptBlocks(cipherText, padded)
	return base64.StdEncoding.EncodeToString(cipherText), nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - (len(data) % blockSize)
	if pad == 0 {
		pad = blockSize
	}
	return append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty data")
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("invalid pkcs7 padding")
	}
	return data[:len(data)-pad], nil
}
