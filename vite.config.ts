import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import laravel from 'laravel-vite-plugin';
import { fileURLToPath } from 'node:url';
import { defineConfig, lazyPlugins } from 'vite-plus';

export default defineConfig(({ isSsrBuild }) => ({
    lint: {
        ignorePatterns: ['public/**', 'bootstrap/ssr/**', 'storage/**', 'web/**', 'website/**'],
        options: { denyWarnings: true, typeAware: true, typeCheck: true },
    },
    fmt: {
        printWidth: 120,
        tabWidth: 4,
        singleQuote: true,
        ignorePatterns: [
            '**/*.md',
            'resources/views/**',
            'web/**',
            'website/**',
            'docs/**',
            'internal/**',
            'dev/**',
            'install/**',
            '.agents/**',
            '.claude/**',
            '.github/**',
            '.air.panel.toml',
            '.golangci.yml',
            'compose.yaml',
            'sqlc.yaml',
        ],
    },
    plugins: lazyPlugins(() => [
        laravel({
            input: ['resources/css/app.css', 'resources/js/app.tsx'],
            refresh: false,
            detectTls: false,
        }),
        inertia(),
        react(),
        tailwindcss(),
    ]),
    resolve: {
        alias: {
            '@': fileURLToPath(new URL('./resources/js', import.meta.url)),
            // The old panel's UI kit, shared until each screen moves over.
            '@legacy': fileURLToPath(new URL('./web/src', import.meta.url)),
        },
        // web/src resolves packages from web/node_modules; one React for both.
        dedupe: ['react', 'react-dom'],
    },
    ssr: isSsrBuild ? { noExternal: true } : undefined,
    server: {
        host: 'localhost',
        watch: { ignored: ['**/storage/**'] },
    },
}));
