// Texts of the Builds section of Settings.

export const en = {
    title: 'Builds',
    what: 'build settings',
    intro: 'CPU and memory that Git builds may use, shared by all builds, so a build cannot starve running apps, and how many builds run at once.',
    cpus: 'CPU cap (cores)',
    cpusHint: (max: number) => `0 means no cap. Up to ${max}, the cores of this server.`,
    memory: 'Memory cap (MB)',
    memoryHint: '0 means no cap. At least 256. A build step that needs more is stopped and the deploy fails.',
    applies:
        'Applies from the next build. Builds run in a separate build container while a cap is set; it is created on the first build (about 100 MB to download).',
    current: (cpus: string, memory: string, concurrent: string) => `Now: ${cpus} · ${memory} · ${concurrent}`,
    cpuNoCap: 'CPU uncapped',
    memoryNoCap: 'memory uncapped',
    cpuValue: (n: number) => `${n} CPU`,
    memoryValue: (mb: number) => `${mb} MB`,
    concurrent: 'Builds at once',
    concurrentHint: '1 to 16. Further Git deploys wait, queued, for a build to finish. Applies at once.',
    sharedCap: (builds: number, cpus: number) =>
        `The CPU cap is shared: ${builds} builds at once on ${cpus} CPU make each build slower. Raise the cap or lower the number.`,
    concurrentValue: (n: number) => (n === 1 ? '1 build at a time' : `${n} builds at a time`),
    defaults: (cpus: string, memory: string, concurrent: string) =>
        `Server default: ${cpus} · ${memory} · ${concurrent}`,
    reset: 'Use server default',
    saved: 'Saved. The next build uses these limits.',
};

export const fr: typeof en = {
    title: 'Builds',
    what: 'paramètres de build',
    intro: 'CPU et mémoire que les builds Git peuvent utiliser, partagés par tous les builds, pour qu’un build ne prive pas les apps en cours, et nombre de builds en parallèle.',
    cpus: 'Limite CPU (cœurs)',
    cpusHint: (max) => `0 = pas de limite. Jusqu’à ${max}, les cœurs de ce serveur.`,
    memory: 'Limite de mémoire (Mo)',
    memoryHint:
        '0 = pas de limite. Au moins 256. Une étape de build qui en demande plus est arrêtée et le déploiement échoue.',
    applies:
        'S’applique au prochain build. Tant qu’une limite est fixée, les builds tournent dans un conteneur de build séparé, créé au premier build (environ 100 Mo à télécharger).',
    current: (cpus, memory, concurrent) => `Actuellement : ${cpus} · ${memory} · ${concurrent}`,
    cpuNoCap: 'CPU sans limite',
    memoryNoCap: 'mémoire sans limite',
    cpuValue: (n) => `${n} CPU`,
    memoryValue: (mb) => `${mb} Mo`,
    concurrent: 'Builds en parallèle',
    concurrentHint:
        'De 1 à 16. Les autres déploiements Git attendent, en file, la fin d’un build. S’applique tout de suite.',
    sharedCap: (builds: number, cpus: number) =>
        `Le plafond CPU est partagé : ${builds} builds en même temps sur ${cpus} CPU ralentissent chaque build. Augmentez le plafond ou réduisez le nombre.`,
    concurrentValue: (n) => (n === 1 ? '1 build à la fois' : `${n} builds à la fois`),
    defaults: (cpus, memory, concurrent) => `Par défaut sur le serveur : ${cpus} · ${memory} · ${concurrent}`,
    reset: 'Revenir au défaut du serveur',
    saved: 'Enregistré. Le prochain build utilise ces limites.',
};

export const ar: typeof en = {
    title: 'البناء',
    what: 'إعدادات البناء',
    intro: 'المعالج والذاكرة المتاحة لعمليات بناء Git، مشتركة بين كل عمليات البناء، حتى لا يحرم البناءُ التطبيقاتِ العاملة من الموارد، وعدد عمليات البناء المتزامنة.',
    cpus: 'حد المعالج (أنوية)',
    cpusHint: (max) => `0 يعني بلا حد. حتى ${max}، عدد أنوية هذا الخادم.`,
    memory: 'حد الذاكرة (ميغابايت)',
    memoryHint: '0 يعني بلا حد. 256 على الأقل. خطوة البناء التي تحتاج أكثر تُوقف ويفشل النشر.',
    applies:
        'يُطبَّق من البناء التالي. ما دام هناك حد، تعمل عمليات البناء في حاوية بناء منفصلة تُنشأ عند أول بناء (نحو 100 ميغابايت للتنزيل).',
    current: (cpus, memory, concurrent) => `حاليًا: ${cpus} · ${memory} · ${concurrent}`,
    cpuNoCap: 'المعالج بلا حد',
    memoryNoCap: 'الذاكرة بلا حد',
    cpuValue: (n) => `${n} CPU`,
    memoryValue: (mb) => `${mb} ميغابايت`,
    concurrent: 'عمليات البناء المتزامنة',
    concurrentHint: 'من 1 إلى 16. عمليات نشر Git الأخرى تنتظر في الطابور حتى ينتهي بناء. يُطبَّق فورًا.',
    sharedCap: (builds: number, cpus: number) =>
        `حد المعالج مشترك: ${builds} عمليات بناء في الوقت نفسه على ${cpus} CPU تجعل كل بناء أبطأ. ارفع الحد أو قلّل العدد.`,
    concurrentValue: (n) => (n === 1 ? 'بناء واحد في كل مرة' : `${n} عمليات بناء في كل مرة`),
    defaults: (cpus, memory, concurrent) => `الافتراضي على الخادم: ${cpus} · ${memory} · ${concurrent}`,
    reset: 'استخدام افتراضي الخادم',
    saved: 'تم الحفظ. يستخدم البناء التالي هذه الحدود.',
};

export const es: typeof en = {
    title: 'Builds',
    what: 'ajustes de build',
    intro: 'CPU y memoria que pueden usar los builds de Git, compartidas por todos, para que un build no deje sin recursos a las apps en marcha, y cuántos builds corren a la vez.',
    cpus: 'Límite de CPU (núcleos)',
    cpusHint: (max) => `0 = sin límite. Hasta ${max}, los núcleos de este servidor.`,
    memory: 'Límite de memoria (MB)',
    memoryHint: '0 = sin límite. Al menos 256. Un paso de build que necesite más se detiene y el despliegue falla.',
    applies:
        'Se aplica desde el próximo build. Mientras haya un límite, los builds corren en un contenedor de build aparte, creado en el primer build (unos 100 MB de descarga).',
    current: (cpus, memory, concurrent) => `Ahora: ${cpus} · ${memory} · ${concurrent}`,
    cpuNoCap: 'CPU sin límite',
    memoryNoCap: 'memoria sin límite',
    cpuValue: (n) => `${n} CPU`,
    memoryValue: (mb) => `${mb} MB`,
    concurrent: 'Builds a la vez',
    concurrentHint:
        'De 1 a 16. Los demás despliegues de Git esperan, en cola, a que termine un build. Se aplica al instante.',
    sharedCap: (builds: number, cpus: number) =>
        `El límite de CPU es compartido: ${builds} builds a la vez con ${cpus} CPU hacen cada build más lento. Sube el límite o baja el número.`,
    concurrentValue: (n) => (n === 1 ? '1 build a la vez' : `${n} builds a la vez`),
    defaults: (cpus, memory, concurrent) => `Por defecto en el servidor: ${cpus} · ${memory} · ${concurrent}`,
    reset: 'Usar el valor del servidor',
    saved: 'Guardado. El próximo build usa estos límites.',
};
