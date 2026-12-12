export function passkeysSupported() {
    return window.isSecureContext && typeof PublicKeyCredential !== 'undefined';
}

function decode(value: string): ArrayBuffer {
    const raw = atob(value.replace(/-/g, '+').replace(/_/g, '/'));
    return Uint8Array.from(raw, (c) => c.charCodeAt(0)).buffer;
}

function encode(value: ArrayBuffer): string {
    return btoa(String.fromCharCode(...new Uint8Array(value)))
        .replace(/\+/g, '-')
        .replace(/\//g, '_')
        .replace(/=+$/, '');
}

function xsrfToken(): string {
    const match = document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/);
    return match ? decodeURIComponent(match[1]) : '';
}

export async function postJSON<T = void>(
    url: string,
    body: unknown = {},
    method: 'POST' | 'DELETE' = 'POST',
): Promise<T> {
    const headers: Record<string, string> = {
        Accept: 'application/json',
        'Content-Type': 'application/json',
    };
    const token = xsrfToken();
    if (token) headers['X-XSRF-TOKEN'] = token;

    const res = await fetch(url, {
        method,
        credentials: 'same-origin',
        headers,
        body: JSON.stringify(body),
    });
    if (res.redirected) throw new Error(res.statusText);
    if (res.status === 204) return undefined as T;
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
        throw new Error(typeof data.message === 'string' ? data.message : res.statusText);
    }
    return data as T;
}

type DescriptorJSON = Omit<PublicKeyCredentialDescriptor, 'id'> & { id: string };
type RequestJSON = Omit<PublicKeyCredentialRequestOptions, 'challenge' | 'allowCredentials'> & {
    challenge: string;
    allowCredentials?: DescriptorJSON[];
};

function assertionJSON(credential: PublicKeyCredential) {
    const response = credential.response as AuthenticatorAssertionResponse;
    return {
        id: credential.id,
        rawId: encode(credential.rawId),
        type: credential.type,
        authenticatorAttachment: credential.authenticatorAttachment,
        clientExtensionResults: credential.getClientExtensionResults(),
        response: {
            clientDataJSON: encode(response.clientDataJSON),
            authenticatorData: encode(response.authenticatorData),
            signature: encode(response.signature),
            userHandle: response.userHandle ? encode(response.userHandle) : null,
        },
    };
}

async function assertPasskey(beginURL: string, cancelledMessage: string) {
    const { publicKey: options } = await postJSON<{ publicKey: RequestJSON }>(beginURL);
    const credential = (await navigator.credentials.get({
        publicKey: {
            ...options,
            challenge: decode(options.challenge),
            allowCredentials: options.allowCredentials?.map((c) => ({ ...c, id: decode(c.id) })),
        },
    })) as PublicKeyCredential | null;
    if (!credential) throw new Error(cancelledMessage);
    return assertionJSON(credential);
}

export async function loginWithPasskey(): Promise<{ redirect: string }> {
    const payload = await assertPasskey('/auth/passkeys/login/begin', 'Passkey sign-in was cancelled.');
    return postJSON<{ redirect: string }>('/auth/passkeys/login/finish', payload);
}

export async function unlockHostWithPasskey(): Promise<void> {
    const payload = await assertPasskey('/auth/passkeys/host-unlock/begin', 'Passkey confirmation was cancelled.');
    await postJSON('/auth/passkeys/host-unlock/finish', payload);
}

export async function confirmWithPasskey(): Promise<void> {
    const payload = await assertPasskey('/auth/passkeys/confirm/begin', 'Passkey confirmation was cancelled.');
    await postJSON('/auth/passkeys/confirm/finish', payload);
}
