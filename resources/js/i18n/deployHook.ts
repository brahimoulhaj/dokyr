// Texts of the deploy webhook panel of an app's settings.

export const en = {
    title: 'Deploy webhook',
    what: 'deploy webhook',
    intro: 'A secret URL that deploys this app: paste it into your Git host to deploy on every push, or call it from CI.',
    off: 'Off. Turn it on to get the URL.',
    turnOn: 'Turn on',
    url: 'Webhook URL',
    gitHowTo: (branch: string) =>
        `GitHub: repository Settings → Webhooks → Add webhook, Payload URL above, Content type application/json, “Just the push event”. GitLab: Settings → Webhooks, Push events. Gitea: Settings → Webhooks. Pushes to ${branch} deploy; other branches are ignored.`,
    imageHowTo:
        'Call it from CI once the image is pushed. With a tag, the app switches to that tag of its image first; without, it redeploys the current one.',
    queued: 'A push that arrives during a deployment runs right after it, once, with the latest commit.',
    unreachable:
        'This browser reaches the panel on a local address; a Git host needs the panel’s public address or domain in the URL.',
    newUrl: 'New URL',
    newUrlConfirm: 'Yes, replace it',
    newUrlHint: 'The current URL stops working.',
    turnOff: 'Turn off',
    turnOffConfirm: 'Yes, turn off',
    pushTitle: 'Deploy on push',
    pushIntro:
        'Which pushes deploy this app. The rules apply to the webhook above and to the GitHub App’s own webhook.',
    appPush: (branch: string) => `Deploy when ${branch} is pushed (GitHub App)`,
    appPushHint:
        'This app’s Git connection is a GitHub App that tells the panel about pushes itself: no webhook to add to the repository. Saved at once.',
    watchPaths: 'Only when these paths change',
    watchPathsHint:
        'One pattern per line, from the repository’s root: a folder (services/api/), a file, * inside a name, ** across folders; a line starting with ! leaves paths out. Empty: every push to the branch deploys. A push that does not list its files (forced, a new branch, a long one) always deploys.',
};

export const fr: typeof en = {
    title: 'Webhook de déploiement',
    what: 'webhook de déploiement',
    intro: 'Une URL secrète qui déploie cette app : collez-la chez votre hébergeur Git pour déployer à chaque push, ou appelez-la depuis la CI.',
    off: 'Désactivé. Activez-le pour obtenir l’URL.',
    turnOn: 'Activer',
    url: 'URL du webhook',
    gitHowTo: (branch) =>
        `GitHub : Settings du dépôt → Webhooks → Add webhook, Payload URL ci-dessus, Content type application/json, « Just the push event ». GitLab : Settings → Webhooks, Push events. Gitea : Settings → Webhooks. Les pushs sur ${branch} déploient ; les autres branches sont ignorées.`,
    imageHowTo:
        'Appelez-la depuis la CI une fois l’image poussée. Avec un tag, l’app passe d’abord à ce tag de son image ; sans tag, elle redéploie l’image actuelle.',
    queued: 'Un push reçu pendant un déploiement est lancé juste après, une seule fois, avec le dernier commit.',
    unreachable:
        'Ce navigateur joint le panneau par une adresse locale ; un hébergeur Git a besoin de l’adresse publique ou du domaine du panneau dans l’URL.',
    newUrl: 'Nouvelle URL',
    newUrlConfirm: 'Oui, la remplacer',
    newUrlHint: 'L’URL actuelle cesse de fonctionner.',
    turnOff: 'Désactiver',
    turnOffConfirm: 'Oui, désactiver',
    pushTitle: 'Déploiement au push',
    pushIntro:
        'Quels pushs déploient cette app. Les règles valent pour le webhook ci-dessus et pour le webhook propre à la GitHub App.',
    appPush: (branch) => `Déployer quand ${branch} est poussée (GitHub App)`,
    appPushHint:
        'La connexion Git de cette app est une GitHub App qui signale elle-même les pushs au panneau : aucun webhook à ajouter au dépôt. Enregistré aussitôt.',
    watchPaths: 'Seulement quand ces chemins changent',
    watchPathsHint:
        'Un motif par ligne, depuis la racine du dépôt : un dossier (services/api/), un fichier, * dans un nom, ** à travers les dossiers ; une ligne commençant par ! exclut des chemins. Vide : chaque push sur la branche déploie. Un push qui ne liste pas ses fichiers (forcé, nouvelle branche, très long) déploie toujours.',
};

export const ar: typeof en = {
    title: 'Webhook النشر',
    what: 'Webhook النشر',
    intro: 'رابط سري ينشر هذا التطبيق: الصقه لدى مستضيف Git للنشر عند كل push، أو استدعه من CI.',
    off: 'معطّل. فعّله للحصول على الرابط.',
    turnOn: 'تفعيل',
    url: 'رابط الـ Webhook',
    gitHowTo: (branch) =>
        `GitHub: إعدادات المستودع ← Webhooks ← Add webhook، الرابط أعلاه في Payload URL، ونوع المحتوى application/json، و«Just the push event». GitLab: ‏Settings ← Webhooks، ‏Push events. ‏Gitea: ‏Settings ← Webhooks. عمليات push إلى ${branch} تنشر؛ الفروع الأخرى تُتجاهل.`,
    imageHowTo:
        'استدعه من CI بعد دفع الصورة. مع وسم (tag) ينتقل التطبيق أولًا إلى ذلك الوسم من صورته؛ ودونه يعيد نشر الصورة الحالية.',
    queued: 'الـ push الذي يصل أثناء نشر يُنفَّذ بعده مباشرة، مرة واحدة، بآخر commit.',
    unreachable:
        'هذا المتصفح يصل إلى لوحة التحكم عبر عنوان محلي؛ يحتاج مستضيف Git إلى العنوان العام للوحة أو نطاقها في الرابط.',
    newUrl: 'رابط جديد',
    newUrlConfirm: 'نعم، استبدله',
    newUrlHint: 'يتوقف الرابط الحالي عن العمل.',
    turnOff: 'تعطيل',
    turnOffConfirm: 'نعم، عطّله',
    pushTitle: 'النشر عند الدفع',
    pushIntro: 'أي عمليات الدفع تنشر هذا التطبيق. تسري القواعد على الـ webhook أعلاه وعلى webhook الخاص بـ GitHub App.',
    appPush: (branch) => `النشر عند الدفع إلى ${branch} (GitHub App)`,
    appPushHint:
        'اتصال Git لهذا التطبيق هو GitHub App يُبلغ اللوحة بعمليات الدفع بنفسه: لا حاجة لإضافة webhook إلى المستودع. يُحفظ فورًا.',
    watchPaths: 'فقط عند تغيّر هذه المسارات',
    watchPathsHint:
        'نمط واحد في كل سطر، من جذر المستودع: مجلد (services/api/)، ملف، * داخل اسم، ** عبر المجلدات؛ السطر الذي يبدأ بـ ! يستثني مسارات. فارغ: كل دفع إلى الفرع ينشر. الدفع الذي لا يسرد ملفاته (قسري، فرع جديد، طويل جدًا) ينشر دائمًا.',
};

export const es: typeof en = {
    title: 'Webhook de despliegue',
    what: 'webhook de despliegue',
    intro: 'Una URL secreta que despliega esta app: pégala en tu host de Git para desplegar en cada push, o llámala desde CI.',
    off: 'Desactivado. Actívalo para obtener la URL.',
    turnOn: 'Activar',
    url: 'URL del webhook',
    gitHowTo: (branch) =>
        `GitHub: Settings del repositorio → Webhooks → Add webhook, la Payload URL de arriba, Content type application/json, “Just the push event”. GitLab: Settings → Webhooks, Push events. Gitea: Settings → Webhooks. Los push a ${branch} despliegan; las demás ramas se ignoran.`,
    imageHowTo:
        'Llámala desde CI cuando la imagen esté subida. Con un tag, la app cambia primero a ese tag de su imagen; sin él, vuelve a desplegar la actual.',
    queued: 'Un push que llega durante un despliegue se ejecuta justo después, una vez, con el último commit.',
    unreachable:
        'Este navegador llega al panel por una dirección local; un host de Git necesita la dirección pública o el dominio del panel en la URL.',
    newUrl: 'Nueva URL',
    newUrlConfirm: 'Sí, reemplazarla',
    newUrlHint: 'La URL actual deja de funcionar.',
    turnOff: 'Desactivar',
    turnOffConfirm: 'Sí, desactivar',
    pushTitle: 'Despliegue al hacer push',
    pushIntro:
        'Qué pushes despliegan esta app. Las reglas valen para el webhook de arriba y para el webhook propio de la GitHub App.',
    appPush: (branch) => `Desplegar cuando se hace push a ${branch} (GitHub App)`,
    appPushHint:
        'La conexión Git de esta app es una GitHub App que avisa ella misma al panel de los pushes: no hay que añadir un webhook al repositorio. Se guarda al instante.',
    watchPaths: 'Solo cuando cambian estas rutas',
    watchPathsHint:
        'Un patrón por línea, desde la raíz del repositorio: una carpeta (services/api/), un archivo, * dentro de un nombre, ** entre carpetas; una línea que empieza por ! excluye rutas. Vacío: cada push a la rama despliega. Un push que no lista sus archivos (forzado, rama nueva, muy largo) despliega siempre.',
};
