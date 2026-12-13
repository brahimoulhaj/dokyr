import { listen } from './live';
function xsrf(): string {
    const match = document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/);
    return match ? decodeURIComponent(match[1]) : '';
}

/** A JSON request to the panel; a refusal comes back as an Error carrying the server's message. */
export async function requestJson<T>(url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    const response = await fetch(url, {
        method: body === undefined ? 'GET' : 'POST',
        headers: {
            Accept: 'application/json',
            ...(body === undefined ? {} : { 'Content-Type': 'application/json', 'X-XSRF-TOKEN': xsrf() }),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
        signal,
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data?.message || response.statusText);
    return data as T;
}

// A dialog may need the result. The job itself survives navigation.
export async function requestJob<T>(url: string, body: unknown): Promise<T> {
    const { id } = await requestJson<{ id: string }>(url, body);
    return new Promise<T>((resolve, reject) => {
        const stop = listen('queue connected', check);
        async function check() {
            try {
                const job = (await requestJson<import('@/types').QueueData>('/queue')).jobs.find((j) => j.id === id);
                if (!job) throw new Error('Job unavailable');
                if (job.status === 'failed') throw new Error(job.step);
                if (job.status !== 'succeeded') return;
                stop();
                resolve(job.result as T);
            } catch (error) {
                stop();
                reject(error);
            }
        }
        void check();
    });
}
