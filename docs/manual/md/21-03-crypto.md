# crypto {#mod-crypto}

Encryption with a secret key, signatures and password hashes, with OpenSSL's libcrypto (linked only when a program
uses the module, as for TLS):

```cgr
key := crypto.newKey()                            // 32 random bytes; keep them secret
sealed := crypto.seal(key, []byte("the plans"))?  // AES-256-GCM
plain := crypto.open(key, sealed)?                // Err: wrong key, or the data was changed

keys := crypto.generateKey()                      // Ed25519
sig := crypto.sign(keys.secret, msg)?
ok := crypto.verify(keys.public, msg, sig)

stored := crypto.hashPassword(password)?          // "$scrypt$15$8$1$<salt>$<hash>"
if crypto.checkPassword(attempt, stored) {
	println("welcome")
}
```

* `seal` puts a random 12-byte nonce in front and a 16-byte tag behind the encrypted data; `open` checks the tag
  before it gives anything back. `sealWith`/`openWith` also check data that is not encrypted (a record id, a user
  name), `sealText`/`openText` give URL-safe base64 for cookies and JSON.
* A key pair has `public` (32 bytes, to share) and `secret` (the 32-byte seed of the private key; `private` is a
  keyword). `keyFromSeed(secret)` makes the pair again from a stored secret key. Signatures are 64 bytes and
  deterministic.
* `hashPassword` uses scrypt with N=2^15, r=8, p=1 and a random salt (about 0.1 s and 32 MB per hash);
  `checkPassword` reads the parameters from the stored text and compares in constant time. `equal(a, b)` compares
  other secrets (tokens) in constant time.
* The results work with other software: Go's `crypto/cipher` opens what `seal` made (nonce first) and `crypto/ed25519`
  verifies the signatures.

{{api:crypto}}
