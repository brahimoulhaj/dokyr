export default import.meta.glob(['../*.ts', '!../index.ts'], { eager: true, import: 'es', query: '?es' })
