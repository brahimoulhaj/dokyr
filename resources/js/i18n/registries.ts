// Texts of the Registry page: private image registries apps pull from.

export const en = {
    title: 'Registries',
    external: 'External registries',
    what: 'registries',
    intro: 'Private image registries apps can pull from. The password or token is checked by signing in, then stored encrypted.',
    listIntro:
        'Where apps pull images from: the built-in registry on this server, and external ones like GHCR, Docker Hub or GitLab.',
    none: 'No registries yet.',
    noneHint:
        'Public images pull without one. Turn on the built-in registry to push your own images from CI, or add an external registry to pull private images.',
    addExternal: 'Add external registry',
    enableBuiltin: 'Enable built-in registry',
    builtinBadge: 'built-in',
    externalBadge: 'external',
    manage: 'Manage',
    add: 'Add registry',
    empty: 'No registries yet.',
    emptyHint: 'Public images pull without one.',
    server: 'Registry',
    serverHint:
        'Host and optional port: ghcr.io, registry.gitlab.com, registry.example.com:5000. docker.io for Docker Hub.',
    username: 'Username',
    password: 'Password or access token',
    passwordHint:
        'A read-only token is enough: GitHub read:packages, GitLab read_registry, Docker Hub read-only access token.',
    name: 'Name (optional)',
    checking: 'Signing in…',
    save: 'Add',
    added: (ago: string) => `added ${ago}`,
};

export const fr: typeof en = {
    title: 'Registres',
    external: 'Registres externes',
    what: 'registres',
    intro: 'Registres d’images privés depuis lesquels les apps peuvent télécharger. Le mot de passe ou jeton est vérifié par une connexion, puis stocké chiffré.',
    listIntro:
        'D’où les apps téléchargent leurs images : le registre intégré sur ce serveur, et des registres externes comme GHCR, Docker Hub ou GitLab.',
    none: 'Aucun registre.',
    noneHint:
        'Les images publiques se téléchargent sans registre. Activez le registre intégré pour pousser vos propres images depuis la CI, ou ajoutez un registre externe pour télécharger des images privées.',
    addExternal: 'Ajouter un registre externe',
    enableBuiltin: 'Activer le registre intégré',
    builtinBadge: 'intégré',
    externalBadge: 'externe',
    manage: 'Gérer',
    add: 'Ajouter un registre',
    empty: 'Aucun registre.',
    emptyHint: 'Les images publiques se téléchargent sans registre.',
    server: 'Registre',
    serverHint:
        'Hôte et port facultatif : ghcr.io, registry.gitlab.com, registry.example.com:5000. docker.io pour Docker Hub.',
    username: 'Utilisateur',
    password: 'Mot de passe ou jeton d’accès',
    passwordHint:
        'Un jeton en lecture seule suffit : GitHub read:packages, GitLab read_registry, jeton Docker Hub en lecture seule.',
    name: 'Nom (facultatif)',
    checking: 'Connexion…',
    save: 'Ajouter',
    added: (ago) => `ajouté ${ago}`,
};

export const ar: typeof en = {
    title: 'السجلات',
    external: 'السجلات الخارجية',
    what: 'السجلات',
    intro: 'سجلات صور خاصة يمكن للتطبيقات السحب منها. تُتحقق كلمة المرور أو الرمز بتسجيل الدخول، ثم تُخزَّن مشفّرة.',
    listIntro: 'مصادر صور التطبيقات: السجل المدمج على هذا الخادم، وسجلات خارجية مثل GHCR وDocker Hub وGitLab.',
    none: 'لا توجد سجلات بعد.',
    noneHint: 'تُسحب الصور العامة دون سجل. فعّل السجل المدمج لدفع صورك من CI، أو أضف سجلًا خارجيًا لسحب الصور الخاصة.',
    addExternal: 'إضافة سجل خارجي',
    enableBuiltin: 'تفعيل السجل المدمج',
    builtinBadge: 'مدمج',
    externalBadge: 'خارجي',
    manage: 'إدارة',
    add: 'إضافة سجل',
    empty: 'لا توجد سجلات بعد.',
    emptyHint: 'الصور العامة تُسحب دون سجل.',
    server: 'السجل',
    serverHint:
        'المضيف ومنفذ اختياري: ghcr.io أو registry.gitlab.com أو registry.example.com:5000. docker.io لـ Docker Hub.',
    username: 'اسم المستخدم',
    password: 'كلمة المرور أو رمز الوصول',
    passwordHint: 'رمز للقراءة فقط يكفي: GitHub read:packages، GitLab read_registry، رمز Docker Hub للقراءة فقط.',
    name: 'الاسم (اختياري)',
    checking: 'جارٍ تسجيل الدخول…',
    save: 'إضافة',
    added: (ago) => `أُضيف ${ago}`,
};

export const es: typeof en = {
    title: 'Registros',
    external: 'Registros externos',
    what: 'registros',
    intro: 'Registros de imágenes privados desde los que las apps pueden descargar. La contraseña o el token se comprueba iniciando sesión y se guarda cifrado.',
    listIntro:
        'De dónde descargan las apps sus imágenes: el registro integrado en este servidor y registros externos como GHCR, Docker Hub o GitLab.',
    none: 'Aún no hay registros.',
    noneHint:
        'Las imágenes públicas se descargan sin registro. Activa el registro integrado para subir tus propias imágenes desde CI, o añade un registro externo para descargar imágenes privadas.',
    addExternal: 'Añadir registro externo',
    enableBuiltin: 'Activar registro integrado',
    builtinBadge: 'integrado',
    externalBadge: 'externo',
    manage: 'Gestionar',
    add: 'Añadir registro',
    empty: 'Aún no hay registros.',
    emptyHint: 'Las imágenes públicas se descargan sin registro.',
    server: 'Registro',
    serverHint:
        'Host y puerto opcional: ghcr.io, registry.gitlab.com, registry.example.com:5000. docker.io para Docker Hub.',
    username: 'Usuario',
    password: 'Contraseña o token de acceso',
    passwordHint:
        'Basta con un token de solo lectura: GitHub read:packages, GitLab read_registry, token de Docker Hub de solo lectura.',
    name: 'Nombre (opcional)',
    checking: 'Iniciando sesión…',
    save: 'Añadir',
    added: (ago) => `añadido ${ago}`,
};
