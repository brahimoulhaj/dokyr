import laravel from 'laravel-vite-plugin';
import { defineConfig } from 'vite-plus';

import base from '../vite.config';

// The Vite server of the compose development stack (dev/web.Dockerfile): vite.config.ts
// without the Herd host and certificate, which a container does not have.
export default defineConfig((env) => {
    const config = base(env);
    const plugins = (config.plugins ?? []).flat();

    return {
        ...config,
        plugins: [
            laravel({ input: ['resources/css/app.css', 'resources/js/app.tsx'], refresh: false, detectTls: false }),
            ...plugins.filter((plugin) => !(plugin && 'name' in plugin && plugin.name === 'laravel')),
        ],
        server: {
            host: '0.0.0.0',
            port: 5173,
            strictPort: true,
            // The address the browser uses: the published port, not the container's.
            hmr: { host: 'localhost', clientPort: Number(process.env.VITE_PORT ?? 5173) },
        },
    };
});
