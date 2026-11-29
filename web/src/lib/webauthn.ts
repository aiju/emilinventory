// Helpers for passkey ceremonies with the Go backend (go-webauthn JSON format).

function b64urlToBuf(s: string): ArrayBuffer {
  const pad = "=".repeat((4 - (s.length % 4)) % 4);
  const bin = atob((s + pad).replace(/-/g, "+").replace(/_/g, "/"));
  const buf = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) buf[i] = bin.charCodeAt(i);
  return buf.buffer;
}

function bufToB64url(b: ArrayBuffer | null): string {
  if (!b) return "";
  const bytes = new Uint8Array(b);
  let s = "";
  for (const x of bytes) s += String.fromCharCode(x);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

async function post(url: string, body?: unknown): Promise<any> {
  const res = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error ?? `${res.status}`);
  return data;
}

function friendly(e: unknown): Error {
  if (e instanceof DOMException) {
    if (e.name === "NotAllowedError") return new Error("Cancelled.");
    if (e.name === "InvalidStateError") return new Error("This device already has a passkey here.");
  }
  return e instanceof Error ? e : new Error(String(e));
}

export function passkeysSupported(): boolean {
  return typeof window.PublicKeyCredential !== "undefined";
}

/** Runs a registration ceremony. beginURL returns {ceremony, options}. */
export async function register(beginURL: string, beginBody?: unknown): Promise<any> {
  const { ceremony, options } = await post(beginURL, beginBody);
  const pk = options.publicKey;
  pk.challenge = b64urlToBuf(pk.challenge);
  pk.user.id = b64urlToBuf(pk.user.id);
  for (const c of pk.excludeCredentials ?? []) c.id = b64urlToBuf(c.id);
  let cred: PublicKeyCredential;
  try {
    cred = (await navigator.credentials.create({ publicKey: pk })) as PublicKeyCredential;
  } catch (e) {
    throw friendly(e);
  }
  const r = cred.response as AuthenticatorAttestationResponse;
  return post(`/auth/register/finish?ceremony=${encodeURIComponent(ceremony)}`, {
    id: cred.id,
    rawId: bufToB64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment,
    clientExtensionResults: cred.getClientExtensionResults(),
    response: {
      clientDataJSON: bufToB64url(r.clientDataJSON),
      attestationObject: bufToB64url(r.attestationObject),
      transports: r.getTransports?.() ?? [],
    },
  });
}

export async function login(): Promise<any> {
  const { ceremony, options } = await post("/auth/login/begin");
  const pk = options.publicKey;
  pk.challenge = b64urlToBuf(pk.challenge);
  for (const c of pk.allowCredentials ?? []) c.id = b64urlToBuf(c.id);
  let cred: PublicKeyCredential;
  try {
    cred = (await navigator.credentials.get({ publicKey: pk })) as PublicKeyCredential;
  } catch (e) {
    throw friendly(e);
  }
  const r = cred.response as AuthenticatorAssertionResponse;
  return post(`/auth/login/finish?ceremony=${encodeURIComponent(ceremony)}`, {
    id: cred.id,
    rawId: bufToB64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment,
    clientExtensionResults: cred.getClientExtensionResults(),
    response: {
      clientDataJSON: bufToB64url(r.clientDataJSON),
      authenticatorData: bufToB64url(r.authenticatorData),
      signature: bufToB64url(r.signature),
      userHandle: bufToB64url(r.userHandle),
    },
  });
}
