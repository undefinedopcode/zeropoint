// SubtleCrypto and CryptoKey ([SecureContext]). Here is what comes before
// the cryptography (webcrypto.go): reading algorithms' dictionaries, key
// usages, formats and JWKs, and refusing them as Chrome does. What fails
// at once says so ("Failed to execute ..."); the rest fails a task later,
// with only the reason, as Chrome's thread pool answers.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var Crypto = g.Crypto;
  if (!host || !host.subtle || !Crypto) return;
  if (!g.isSecureContext) { delete Crypto.prototype.randomUUID; return; }
  var Promise = g.Promise, DOMException = g.DOMException, U8 = g.Uint8Array, AB = g.ArrayBuffer;
  var isView = AB.isView, enc = new g.TextEncoder(), dec = new g.TextDecoder("utf-8", { ignoreBOM: false });
  var bufLength = Object.getOwnPropertyDescriptor(AB.prototype, "byteLength").get;

  // ------------------------------------------------------ bytes --
  function isBuf(x) { try { bufLength.call(x); return true; } catch (e) { return false; } }
  function isShared(b) { return typeof g.SharedArrayBuffer === "function" ? b instanceof g.SharedArrayBuffer : !isBuf(b); }
  function isSource(x) { return isView(x) || isBuf(x); }
  // source is an argument that must be a BufferSource; copy is its bytes
  // now (none, if it's been detached).
  function source(x) {
    if (!isSource(x)) throw new TypeError("The provided value is not of type '(ArrayBuffer or ArrayBufferView)'.");
    if (isView(x) && isShared(x.buffer)) throw new TypeError("The provided ArrayBufferView value must not be shared.");
    return x;
  }
  function copy(x) {
    try { return isView(x) ? x.buffer.slice(x.byteOffset, x.byteOffset + x.byteLength) : AB.prototype.slice.call(x, 0); } catch (e) { return new AB(0); }
  }

  // ------------------------------------------------------- keys --
  var keys = new WeakMap(); // each one's {h, type, extractable, algorithm, usages}
  function CryptoKey() { throw new TypeError("Illegal constructor"); }
  ["type", "extractable", "algorithm", "usages"].forEach(function (k) {
    var get = { get [k]() { var r = keys.get(this); if (!r) throw new TypeError("Illegal invocation"); return r[k]; } };
    Object.defineProperty(CryptoKey.prototype, k, { get: Object.getOwnPropertyDescriptor(get, k).get, enumerable: true, configurable: true });
  });
  last(CryptoKey);
  function last(C) {
    Object.defineProperty(C, "prototype", { writable: false });
    delete C.prototype.constructor;
    Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
  }
  function makeKey(r, extractable, usages) {
    var k = Object.create(CryptoKey.prototype), a = r.algorithm;
    if (a.hash) a.hash = { name: a.hash };
    if (a.publicExponent) a.publicExponent = new U8(a.publicExponent);
    keys.set(k, { h: r.h, type: r.type, extractable: extractable, algorithm: a, usages: usages });
    return k;
  }
  function keyArg(k, i) {
    var r = keys.get(k);
    if (!r) throw new TypeError("parameter " + i + " is not of type 'CryptoKey'.");
    return r;
  }
  // (a clone has the same material, and its own objects)
  if (host.cloneKit) host.cloneKit("CryptoKey", CryptoKey, function (k) {
    var r = keys.get(k);
    return r && [r.h, r.extractable, r.usages];
  }, function (h, extractable, usages) { return makeKey(host.cryptoKey(h), extractable, usages); });

  // ----------------------------------------------------- usages --
  var usageOrder = ["encrypt", "decrypt", "sign", "verify", "deriveKey", "deriveBits", "wrapKey", "unwrapKey", "encapsulateKey", "encapsulateBits", "decapsulateKey", "decapsulateBits"];
  var cipherUses = ["encrypt", "decrypt", "wrapKey", "unwrapKey"], signs = { public: ["verify"], private: ["sign"] };
  var derives = ["deriveKey", "deriveBits"], agrees = { public: [], private: derives };
  var kems = { public: ["encapsulateKey", "encapsulateBits"], private: ["decapsulateKey", "decapsulateBits"] };
  var uses = {
    "HMAC": { secret: ["sign", "verify"] },
    "AES-GCM": { secret: cipherUses }, "AES-CBC": { secret: cipherUses }, "AES-CTR": { secret: cipherUses },
    "AES-KW": { secret: ["wrapKey", "unwrapKey"] }, "ChaCha20-Poly1305": { secret: cipherUses },
    "HKDF": { secret: derives }, "PBKDF2": { secret: derives },
    "RSASSA-PKCS1-v1_5": signs, "RSA-PSS": signs, "ECDSA": signs, "Ed25519": signs, "ML-DSA-44": signs, "ML-DSA-65": signs, "ML-DSA-87": signs,
    "RSA-OAEP": { public: ["encrypt", "wrapKey"], private: ["decrypt", "unwrapKey"] },
    "ECDH": agrees, "X25519": agrees, "ML-KEM-768": kems, "ML-KEM-1024": kems, "MLKEM768-X25519": kems,
  };
  function usageArg(v) {
    if (v === null || typeof v !== "object" && typeof v !== "function" || typeof v[Symbol.iterator] !== "function")
      throw new TypeError("The provided value cannot be converted to a sequence.");
    var l = Array.from(v, String);
    if (!l.every(function (u) { return usageOrder.indexOf(u) >= 0; })) throw new TypeError("Invalid keyUsages argument");
    return usageOrder.filter(function (u) { return l.indexOf(u) >= 0; });
  }
  function within(l, of) { return l.every(function (u) { return of.indexOf(u) >= 0; }); }
  var badUsage = "Cannot create a key using the specified key usages.", noUsage = "Usages cannot be empty when creating a key.";

  // ------------------------------------------------- algorithms --
  // An algorithm's parameters: what reads each member of its dictionary,
  // in order. They get the dictionary, the member, and its name for errors.
  function missing(what) { throw new TypeError(what + ": Missing required property"); }
  function uint(bits, optional) {
    return function (a, k, what) {
      var v = a[k];
      if (v === undefined) { if (optional) return undefined; missing(what); }
      v = Number(v);
      if (!isFinite(v)) throw new TypeError(what + ": Is not a number");
      v = Math.trunc(v);
      if (v < 0 || v >= Math.pow(2, bits)) throw new TypeError(what + ": Outside of numeric range");
      return v + 0;
    };
  }
  function bytes(optional) {
    return function (a, k, what) {
      var v = a[k];
      if (v === undefined) { if (optional) return undefined; missing(what); }
      if (!isSource(v)) throw new TypeError(what + ": Not a BufferSource");
      return copy(v);
    };
  }
  function exponent(a, k, what) {
    var v = a[k];
    if (!(v instanceof U8)) throw new TypeError(what + ": Missing or not a Uint8Array");
    return copy(v);
  }
  function hash(a, k, what) {
    var v = a[k];
    if (v === undefined || v === null) throw new TypeError(what + ": Missing or not an AlgorithmIdentifier");
    return normalize("digest", v, what + ": ").name;
  }
  function curve(a, k, what) {
    var v = a[k];
    if (v === undefined) throw new TypeError(what + ": Missing or not a string");
    v = String(v);
    if (v !== "P-256" && v !== "P-384" && v !== "P-521") throw new DOMException(what.split(":")[0] + ": Unrecognized namedCurve", "NotSupportedError");
    return v;
  }
  function peer(a, k, what) {
    var v = a[k];
    if (v === undefined) missing(what);
    if (!keys.has(v)) throw new TypeError(what + ": Must be a CryptoKey");
    return keys.get(v).h;
  }
  var none = null;
  var aesGen = ["AesKeyGenParams", { length: uint(16) }], aesLen = ["AesDerivedKeyParams", { length: uint(16) }];
  var hmacImport = ["HmacImportParams", { hash: hash, length: uint(32, true) }];
  var rsaGen = ["RsaHashedKeyGenParams", { modulusLength: uint(32), publicExponent: exponent, hash: hash }], rsaImport = ["RsaHashedImportParams", { hash: hash }];
  var ecGen = ["EcKeyGenParams", { namedCurve: curve }], ecImport = ["EcKeyImportParams", { namedCurve: curve }];
  var aead = ["AeadParams", { iv: bytes(), additionalData: bytes(true), tagLength: uint(8, true) }];
  var context = ["ContextParams", { context: bytes(true) }];
  function each(names, v, o) { names.split(" ").forEach(function (n) { o[n] = v; }); return o; }
  var aes = "AES-CBC AES-CTR AES-GCM AES-KW", rsa = "RSASSA-PKCS1-v1_5 RSA-PSS RSA-OAEP", mldsa = "ML-DSA-44 ML-DSA-65 ML-DSA-87", mlkem = "ML-KEM-768 ML-KEM-1024 MLKEM768-X25519";
  var okp = "Ed25519 X25519";
  var ciphers = {
    "AES-CBC": ["AesCbcParams", { iv: bytes() }], "AES-CTR": ["AesCtrParams", { counter: bytes(), length: uint(8) }],
    "AES-GCM": aead, "ChaCha20-Poly1305": aead, "RSA-OAEP": ["RsaOaepParams", { label: bytes(true) }],
  };
  var signers = each(mldsa, context, { "HMAC": none, "RSASSA-PKCS1-v1_5": none, "RSA-PSS": ["RsaPssParams", { saltLength: uint(32) }], "ECDSA": ["EcdsaParams", { hash: hash }], "Ed25519": none });
  var pairs = each(rsa + " ECDSA ECDH " + okp + " " + mldsa + " " + mlkem, none, {});
  // The operations, and the parameters of each algorithm that has it.
  var ops = {
    "digest": each("SHA-1 SHA-256 SHA-384 SHA-512", none, {}),
    "generateKey": each(aes, aesGen, each(rsa, rsaGen, each("ECDSA ECDH", ecGen, each(okp + " ChaCha20-Poly1305 " + mldsa + " " + mlkem, none,
      { "HMAC": ["HmacKeyGenParams", { hash: hash, length: uint(32, true) }] })))),
    "importKey": each(aes, none, each(rsa, rsaImport, each("ECDSA ECDH", ecImport, each(okp + " ChaCha20-Poly1305 HKDF PBKDF2 " + mldsa + " " + mlkem, none, { "HMAC": hmacImport })))),
    "exportKey": each(aes + " HMAC ChaCha20-Poly1305", none, Object.assign({}, pairs)),
    "getPublicKey": pairs,
    "encrypt": ciphers, "decrypt": ciphers, "sign": signers, "verify": signers,
    "deriveBits": each("ECDH X25519", ["EcdhKeyDeriveParams", { public: peer }], {
      "HKDF": ["HkdfParams", { hash: hash, salt: bytes(), info: bytes() }], "PBKDF2": ["Pbkdf2Params", { salt: bytes(), iterations: uint(32), hash: hash }],
    }),
    "wrapKey": { "AES-KW": none }, "unwrapKey": { "AES-KW": none },
    "get key length": each(aes, aesLen, { "HMAC": hmacImport, "HKDF": none, "PBKDF2": none, "ChaCha20-Poly1305": none }),
    "encapsulate": each(mlkem, none, {}), "decapsulate": each(mlkem, none, {}),
  };
  var names = {};
  function upper(s) { return s.replace(/[a-z]+/g, function (x) { return x.toUpperCase(); }); }
  Object.keys(ops).forEach(function (op) { Object.keys(ops[op]).forEach(function (n) { names[upper(n)] = n; }); });

  // normalize is alg for op: {name, and its parameters}. said is what op
  // is called to the page, at the start of errors.
  function normalize(op, alg, pre, said) {
    pre = pre || "";
    var name = alg;
    if (alg !== null && (typeof alg === "object" || typeof alg === "function")) {
      name = alg.name;
      if (name === undefined || name === null) throw new TypeError(pre + "Algorithm: name: Missing or not a string");
    }
    var n = upper(String(name));
    if (!Object.prototype.hasOwnProperty.call(names, n)) throw new DOMException(pre + "Algorithm: Unrecognized name", "NotSupportedError");
    n = names[n];
    var t = ops[op];
    if (!Object.prototype.hasOwnProperty.call(t, n)) throw new DOMException(pre + n + ": Unsupported operation: " + (said || op), "NotSupportedError");
    var out = { name: n }, p = t[n];
    if (p) {
      var d = alg !== null && typeof alg === "object" || typeof alg === "function" ? alg : {};
      for (var k in p[1]) {
        var v = p[1][k](d, k, pre + p[0] + ": " + k);
        if (v !== undefined) out[k] = v;
      }
    }
    return out;
  }
  // wrapper is wrapping algorithm alg, and the operation that does it: its
  // own, or encryption.
  function wrapper(op, alg) {
    var a;
    try { a = normalize(op, alg); } catch (e) {
      try { a = normalize(op === "wrapKey" ? "encrypt" : "decrypt", alg, "", op); } catch (e2) { throw e2; }
      return [op === "wrapKey" ? "encrypt" : "decrypt", a];
    }
    return [op, a];
  }

  // -------------------------------------------------- operations --
  // fail rejects later (with only the message).
  function fail(name, msg) { return Promise.resolve().then(function () { throw name === "TypeError" ? new TypeError(msg) : new DOMException(msg, name); }); }
  // run has Go do an operation.
  function run() {
    var args = Array.prototype.slice.call(arguments);
    return new Promise(function (resolve, reject) {
      args.unshift(function (e, m, v) {
        if (e) reject(e === "TypeError" ? new TypeError(m) : new DOMException(m, e)); else resolve(v);
      });
      host.subtle.apply(host, args);
    });
  }
  // unfit says why key isn't for use with a, if it isn't.
  function unfit(key, a, usage) {
    if (key.algorithm.name !== a.name) return "key.algorithm does not match that of operation";
    if (key.usages.indexOf(usage) < 0) return "key.usages does not permit this operation";
    return "";
  }
  var formats = ["raw", "spki", "pkcs8", "jwk", "raw-public", "raw-seed", "raw-secret"];
  function formatArg(f) {
    f = String(f);
    if (formats.indexOf(f) < 0) throw new TypeError("Invalid keyFormat argument: " + f);
    return f;
  }
  // plain is a format as Go's code has it: "raw" by its newer names too.
  // (The newer algorithms have only those.)
  function plain(f, name) {
    if (/^ML|^ChaCha/.test(name)) return f;
    return f === (uses[name].secret ? "raw-secret" : "raw-public") ? "raw" : f;
  }

  var jwkMembers = ["alg", "crv", "d", "dp", "dq", "e", "ext", "k", "key_ops", "kty", "n", "oth", "p", "priv", "pub", "q", "qi", "use", "x", "y"];
  // jwkOf is x as a JsonWebKey dictionary.
  function jwkOf(x) {
    var j = {};
    if (x === undefined || x === null) return j;
    jwkMembers.forEach(function (k) {
      var v = x[k];
      if (v === undefined) return;
      j[k] = k === "ext" ? Boolean(v) : k === "key_ops" ? Array.from(v, String) : k === "oth" ? Array.from(v) : String(v);
    });
    return j;
  }
  // jwkWrong is what's wrong with a JWK whatever its key: its type, and
  // what it says it's for.
  function jwkWrong(j, a, extractable, usages) {
    var kty = uses[a.name].secret ? "oct" : /^RSA/.test(a.name) ? "RSA" : /^EC/.test(a.name) ? "EC" : /^ML/.test(a.name) ? "AKP" : "OKP";
    if (j.kty === undefined) return 'The required JWK member "kty" was missing';
    if (j.kty !== kty) return 'The JWK "kty" member was not "' + kty + '"';
    if (j.ext === false && extractable) return 'The "ext" member of the JWK dictionary is inconsistent what that specified by the Web Crypto call';
    var superset = "member was inconsistent with that specified by the Web Crypto call. The JWK usage must be a superset of those requested";
    if (j.key_ops) {
      if (new Set(j.key_ops).size !== j.key_ops.length) return 'The "key_ops" member of the JWK dictionary contains duplicate usages.';
      if (!within(usages, j.key_ops)) return 'The JWK "key_ops" ' + superset;
    }
    if (j.use !== undefined && usages.length && j.use !== (usages.indexOf("sign") >= 0 || usages.indexOf("verify") >= 0 ? "sig" : "enc")) return 'The JWK "use" ' + superset;
    return "";
  }

  // importing is importKey of what's been read: data the bytes, or a JWK.
  function importing(format, data, a, extractable, usages) {
    var of = uses[a.name], f = plain(format, a.name);
    var type = of.secret ? "secret" : f === "pkcs8" || f === "raw-seed" || f === "jwk" && (data.d !== undefined || data.priv !== undefined) ? "private" : "public";
    if (!within(usages, of[type])) return fail("SyntaxError", badUsage);
    var kdf = of.secret === derives;
    if (f === "jwk") {
      if (kdf) return fail("NotSupportedError", "Unsupported import key format for algorithm");
      var wrong = jwkWrong(data, a, extractable, usages);
      if (wrong) return fail("DataError", wrong);
    }
    if (kdf && extractable && f === "raw") return fail("SyntaxError", "KDF keys must set extractable=false");
    return run("importKey", f, data, a).then(function (r) {
      if (r.type !== "public" && !usages.length) throw new DOMException(noUsage, "SyntaxError");
      return makeKey(r, extractable, usages);
    });
  }
  function exporting(format, key) {
    return run("exportKey", plain(format, key.algorithm.name), key.h).then(function (r) {
      if (format !== "jwk") return r;
      r.ext = key.extractable;
      r.key_ops = key.usages.slice();
      var j = {};
      jwkMembers.forEach(function (k) { if (r[k] !== undefined) j[k] = r[k]; });
      return j;
    });
  }
  // keyLength is how many bits of key a derived key's algorithm takes
  // (null: any), or a string: why it can't be.
  function keyLength(a) {
    if (/^AES/.test(a.name)) return a.length === 128 || a.length === 192 || a.length === 256 ? a.length : "OperationError:AES key length must be 128 or 256 bits";
    if (a.name === "HMAC") return a.length === undefined ? (a.hash === "SHA-384" || a.hash === "SHA-512" ? 1024 : 512) : a.length || "TypeError:HMAC key length must not be zero";
    return a.name === "ChaCha20-Poly1305" ? 256 : null;
  }
  // (an optional [EnforceRange] unsigned long)
  function lengthArg(n) {
    if (n === undefined || n === null) return null;
    n = Number(n);
    if (n !== n) throw new TypeError("Value is not of type 'unsigned long'.");
    if (!isFinite(n)) throw new TypeError("Value is infinite and not of type 'unsigned long'.");
    n = Math.trunc(n);
    if (n < 0 || n > 0xffffffff) throw new TypeError("Value is outside the 'unsigned long' value range.");
    return n + 0;
  }
  function cipher(op) {
    return function (algorithm, key, data) {
      key = keyArg(key, 2);
      source(data);
      var a = normalize(op, algorithm), d = copy(data), why = unfit(key, a, op);
      return why ? fail("InvalidAccessError", why) : run(op, a, key.h, d);
    };
  }
  function encapsulating(a, key, usage) {
    var why = unfit(key, a, usage);
    return why ? fail("InvalidAccessError", why) : run("encapsulate", a, key.h);
  }
  function decapsulating(a, key, data, usage) {
    var why = unfit(key, a, usage);
    return why ? fail("InvalidAccessError", why) : run("decapsulate", a, key.h, data);
  }

  var methods = {
    decrypt: cipher("decrypt"),
    deriveBits: function (algorithm, baseKey, length) {
      baseKey = keyArg(baseKey, 2);
      length = lengthArg(length);
      var a = normalize("deriveBits", algorithm), why = unfit(baseKey, a, "deriveBits");
      return why ? fail("InvalidAccessError", why) : run("deriveBits", a, baseKey.h, length);
    },
    deriveKey: function (algorithm, baseKey, derivedKeyType, extractable, keyUsages) {
      baseKey = keyArg(baseKey, 2);
      extractable = Boolean(extractable);
      var usages = usageArg(keyUsages), a = normalize("deriveBits", algorithm, "", "deriveKey");
      var into = normalize("importKey", derivedKeyType), lengthOf = normalize("get key length", derivedKeyType);
      var why = unfit(baseKey, a, "deriveKey");
      if (why) return fail("InvalidAccessError", why);
      var n = keyLength(lengthOf);
      if (typeof n === "string") return fail(n.split(":")[0], n.slice(n.indexOf(":") + 1));
      return run("deriveBits", a, baseKey.h, n).then(function (b) { return importing("raw-secret", b, into, extractable, usages); });
    },
    digest: function (algorithm, data) {
      source(data);
      var a = normalize("digest", algorithm);
      return run("digest", a, copy(data));
    },
    encrypt: cipher("encrypt"),
    exportKey: function (format, key) {
      format = formatArg(format);
      key = keyArg(key, 2);
      normalize("exportKey", key.algorithm.name);
      if (!key.extractable) throw new DOMException("key is not extractable", "InvalidAccessError");
      return exporting(format, key);
    },
    generateKey: function (algorithm, extractable, keyUsages) {
      extractable = Boolean(extractable);
      var usages = usageArg(keyUsages), a = normalize("generateKey", algorithm), of = uses[a.name];
      if (!within(usages, of.secret || of.public.concat(of.private))) return fail("SyntaxError", badUsage);
      var priv = of.secret ? usages : usages.filter(function (u) { return of.private.indexOf(u) >= 0; });
      if (!priv.length && fits("generateKey", a, null)) return fail("SyntaxError", noUsage);
      return run("generateKey", a).then(function (r) {
        if (of.secret) return makeKey(r, extractable, usages);
        var pub = usages.filter(function (u) { return of.public.indexOf(u) >= 0; });
        return { privateKey: makeKey(r[1], extractable, priv), publicKey: makeKey(r[0], true, pub) };
      });
    },
    importKey: function (format, keyData, algorithm, extractable, keyUsages) {
      format = formatArg(format);
      var buf = isSource(keyData);
      if (buf) source(keyData);
      else if (keyData !== undefined && keyData !== null && typeof keyData !== "object" && typeof keyData !== "function")
        throw new TypeError("The provided value is not of type '(ArrayBuffer or ArrayBufferView or JsonWebKey)'.");
      var j = buf ? null : jwkOf(keyData);
      extractable = Boolean(extractable);
      var usages = usageArg(keyUsages);
      if (buf && format === "jwk") throw new TypeError("Key data must be an object for JWK import");
      if (!buf && format !== "jwk") throw new TypeError("Key data must be a BufferSource for non-JWK formats");
      var a = normalize("importKey", algorithm);
      return importing(format, buf ? copy(keyData) : j, a, extractable, usages);
    },
    sign: cipher("sign"),
    unwrapKey: function (format, wrappedKey, unwrappingKey, unwrapAlgorithm, unwrappedKeyAlgorithm, extractable, keyUsages) {
      format = formatArg(format);
      source(wrappedKey);
      unwrappingKey = keyArg(unwrappingKey, 3);
      extractable = Boolean(extractable);
      var usages = usageArg(keyUsages), w = wrapper("unwrapKey", unwrapAlgorithm), a = normalize("importKey", unwrappedKeyAlgorithm);
      var data = copy(wrappedKey), why = unfit(unwrappingKey, w[1], "unwrapKey");
      if (why) return fail("InvalidAccessError", why);
      return run(w[0], w[1], unwrappingKey.h, data).then(function (b) {
        if (format === "jwk") {
          var j;
          try { j = JSON.parse(dec.decode(b)); } catch (e) { j = null; }
          if (j === null || typeof j !== "object" || Array.isArray(j)) throw new DOMException("JWK input could not be parsed to a JSON dictionary", "DataError");
          b = jwkOf(j);
        }
        return importing(format, b, a, extractable, usages);
      });
    },
    verify: function (algorithm, key, signature, data) {
      key = keyArg(key, 2);
      source(signature);
      source(data);
      var a = normalize("verify", algorithm), s = copy(signature), d = copy(data), why = unfit(key, a, "verify");
      return why ? fail("InvalidAccessError", why) : run("verify", a, key.h, s, d);
    },
    wrapKey: function (format, key, wrappingKey, wrapAlgorithm) {
      format = formatArg(format);
      key = keyArg(key, 2);
      wrappingKey = keyArg(wrappingKey, 3);
      var w = wrapper("wrapKey", wrapAlgorithm), why = unfit(wrappingKey, w[1], "wrapKey");
      if (why) return fail("InvalidAccessError", why);
      normalize("exportKey", key.algorithm.name);
      if (!key.extractable) return fail("InvalidAccessError", "key is not extractable");
      return exporting(format, key).then(function (r) {
        return run(w[0], w[1], wrappingKey.h, format === "jwk" ? enc.encode(JSON.stringify(r)).buffer : r);
      });
    },
    decapsulateBits: function (decapsulationAlgorithm, decapsulationKey, ciphertext) {
      decapsulationKey = keyArg(decapsulationKey, 2);
      source(ciphertext);
      var a = normalize("decapsulate", decapsulationAlgorithm, "", "decapsulateBits");
      return decapsulating(a, decapsulationKey, copy(ciphertext), "decapsulateBits");
    },
    decapsulateKey: function (decapsulationAlgorithm, decapsulationKey, ciphertext, sharedKeyAlgorithm, extractable, keyUsages) {
      decapsulationKey = keyArg(decapsulationKey, 2);
      source(ciphertext);
      extractable = Boolean(extractable);
      var usages = usageArg(keyUsages), a = normalize("decapsulate", decapsulationAlgorithm, "", "decapsulateKey"), into = normalize("importKey", sharedKeyAlgorithm);
      return decapsulating(a, decapsulationKey, copy(ciphertext), "decapsulateKey").then(function (b) { return importing("raw-secret", b, into, extractable, usages); });
    },
    encapsulateBits: function (encapsulationAlgorithm, encapsulationKey) {
      encapsulationKey = keyArg(encapsulationKey, 2);
      var a = normalize("encapsulate", encapsulationAlgorithm, "", "encapsulateBits");
      return encapsulating(a, encapsulationKey, "encapsulateBits").then(function (r) { return { ciphertext: r[1], sharedKey: r[0] }; });
    },
    encapsulateKey: function (encapsulationAlgorithm, encapsulationKey, sharedKeyAlgorithm, extractable, keyUsages) {
      encapsulationKey = keyArg(encapsulationKey, 2);
      extractable = Boolean(extractable);
      var usages = usageArg(keyUsages), a = normalize("encapsulate", encapsulationAlgorithm, "", "encapsulateKey"), into = normalize("importKey", sharedKeyAlgorithm);
      return encapsulating(a, encapsulationKey, "encapsulateKey").then(function (r) {
        return importing("raw-secret", r[0], into, extractable, usages).then(function (k) { return { ciphertext: r[1], sharedKey: k }; });
      });
    },
    getPublicKey: function (key, keyUsages) {
      key = keyArg(key, 1);
      var usages = usageArg(keyUsages), n = key.algorithm.name;
      normalize("getPublicKey", n);
      if (key.type !== "private") return fail("InvalidAccessError", "The key is not of the expected type");
      if (!within(usages, uses[n].public)) return fail("SyntaxError", badUsage);
      return run("publicKey", key.h).then(function (r) { return makeKey(r, true, usages); });
    },
  };

  // ---------------------------------------------------- supports --
  // fits says whether op would do with algorithm a's parameters.
  function fits(op, a, length) {
    var n = a.name;
    if (op === "generateKey") {
      if (/^AES/.test(n)) return typeof keyLength(a) === "number";
      if (n === "HMAC") return a.length !== 0;
      if (/^RSA/.test(n)) {
        var e = new U8(a.publicExponent).join().replace(/^(0,)+/, "");
        return a.modulusLength >= 256 && a.modulusLength <= 8192 && a.modulusLength % 8 === 0 && (e === "3" || e === "1,0,1");
      }
    } else if (op === "encrypt" || op === "decrypt") {
      if (n === "AES-CBC") return a.iv.byteLength === 16;
      if (n === "AES-CTR") return a.counter.byteLength === 16 && a.length >= 1 && a.length <= 128;
      if (n === "AES-GCM") return a.iv.byteLength > 0 && (a.tagLength === undefined || [32, 64, 96, 104, 112, 120, 128].indexOf(a.tagLength) >= 0);
      if (n === "ChaCha20-Poly1305") return a.iv.byteLength === 12 && (a.tagLength === undefined || a.tagLength === 128);
    } else if (op === "sign" || op === "verify") {
      if (a.context) return a.context.byteLength <= 255;
    } else if (op === "deriveBits") {
      if (n === "HKDF") return length !== null && length % 8 === 0 && length / 8 <= 255 * { "SHA-1": 20, "SHA-256": 32, "SHA-384": 48, "SHA-512": 64 }[a.hash];
      if (n === "PBKDF2") return length !== null && length % 8 === 0 && a.iterations > 0;
      if (n === "X25519") return length === null || length <= 256;
      return length === null || length <= Math.ceil({ "P-256": 256, "P-384": 384, "P-521": 528 }[host.cryptoKey(a.public).algorithm.namedCurve]);
    }
    return true;
  }
  // shared says whether a KEM's 256-bit secret can be a key for alg.
  function sharedFor(alg) {
    var a = normalize("importKey", alg);
    return Boolean(uses[a.name].secret) && (a.name !== "HMAC" || a.length === undefined || a.length > 248 && a.length <= 256);
  }
  function supports(operation, algorithm) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'supports' on 'SubtleCrypto': 2 arguments required, but only " + arguments.length + " present.");
    var op = String(operation), x = arguments[2], a;
    if (!Object.prototype.hasOwnProperty.call(methods, op)) return false;
    try {
      switch (op) {
        case "encapsulateBits": case "encapsulateKey": case "decapsulateBits": case "decapsulateKey":
          normalize(op.slice(0, 11) === "encapsulate" ? "encapsulate" : "decapsulate", algorithm);
          return op.slice(11) === "Bits" || sharedFor(x);
        case "wrapKey": case "unwrapKey":
          a = wrapper(op, algorithm);
          if (!fits(a[0], a[1], null)) return false;
          if (x !== undefined && x !== null) normalize(op === "wrapKey" ? "exportKey" : "importKey", x);
          return true;
        case "deriveKey":
          var n = keyLength(normalize("get key length", x));
          normalize("importKey", x);
          return typeof n !== "string" && fits("deriveBits", normalize("deriveBits", algorithm), n);
        case "deriveBits":
          return fits(op, normalize(op, algorithm), lengthArg(x));
      }
      return fits(op, normalize(op, algorithm), null);
    } catch (e) { return false; }
  }

  // --------------------------------------------------- interfaces --
  function SubtleCrypto() { throw new TypeError("Illegal constructor"); }
  Object.keys(methods).forEach(function (k) {
    var f = methods[k], want = k === "deriveBits" ? 2 : f.length, pre = "Failed to execute '" + k + "' on 'SubtleCrypto': ";
    // (what's thrown rejects)
    var p = { [k]() {
      try {
        if (this !== subtle) throw new TypeError(pre + "Illegal invocation");
        if (arguments.length < want) throw new TypeError(pre + want + " argument" + (want > 1 ? "s" : "") + " required, but only " + arguments.length + " present.");
        return f.apply(this, arguments);
      } catch (e) { return Promise.reject(e); }
    } }[k];
    Object.defineProperty(SubtleCrypto.prototype, k, { value: p, writable: true, enumerable: true, configurable: true });
  });
  last(SubtleCrypto);
  Object.defineProperty(SubtleCrypto, "supports", { value: supports, writable: true, enumerable: true, configurable: true });
  var subtle = Object.create(SubtleCrypto.prototype);
  var cryptoObj = g.crypto;
  Object.defineProperty(Crypto.prototype, "subtle", { get: Object.getOwnPropertyDescriptor({ get subtle() {
    if (this !== cryptoObj) throw new TypeError("Illegal invocation");
    return subtle;
  } }, "subtle").get, enumerable: true, configurable: true });
  last(Crypto);
  // (getRandomValues comes first; the rest, for secure contexts, after)
  ["subtle", "randomUUID"].forEach(function (k) {
    var d = Object.getOwnPropertyDescriptor(Crypto.prototype, k);
    delete Crypto.prototype[k];
    d.enumerable = true;
    Object.defineProperty(Crypto.prototype, k, d);
  });
  [SubtleCrypto, CryptoKey].forEach(function (C) { Object.defineProperty(g, C.name, { value: C, writable: true, configurable: true }); });
})(globalThis);
