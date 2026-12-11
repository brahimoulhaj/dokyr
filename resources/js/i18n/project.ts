// Texts of a project's page: its apps, the new app form and the project settings.

export const en = {
    databasesIntro:
        'Database instances belonging to this project, with their databases and current status. Open an instance to manage databases, users and permissions.',
    what: 'project',
    back: '← Projects',
    newApp: 'New app',
    apps: 'Apps',
    appCount: (n: number) => (n === 1 ? '1 app' : `${n} apps`),
    appsWhat: 'apps',
    emptyTitle: 'No apps in this project yet.',
    emptyHint:
        'An app runs one container, from a ready image or built from a Git repository. Give it an address and it is served over HTTPS.',
    port: (port: number) => `port ${port}`,
    containerPort: 'Container port',
    nameTitle: 'Lowercase letters, digits and dashes',
    portHint:
        'The port is the one the container listens on; it is not published on the server. Nothing runs until you deploy.',
    createApp: 'Create app',
    envTab: 'Environment',
    envTitle: 'Shared variables',
    envHint:
        'Variables every app of this project can use. In an app, write ${project.NAME} in a value to use one. Keep secrets in each app: a shared value can reach every app. Apps get changes on their next deploy.',
    envInherit: 'Every app inherits all of these',
    envInheritHint:
        'Off: an app only gets the ones it references as ${project.NAME}. On: every app gets them all; a variable the app sets itself wins.',
    settingsTitle: 'Project settings',
    deleteBlocked: 'Delete the apps in this project before deleting it.',
    deleteWarning: 'Deleting a project cannot be undone.',
    deleteProject: 'Delete project',
    selectAll: 'Select all',
    selectApp: (name: string) => `Select ${name}`,
    selected: (n: number) => `${n} selected`,
    bulkDelete: 'Delete',
    selectedLabel: 'selected',
    clearSelection: 'Clear selection',
    bulkActions: 'Actions for the selected apps',
    bulkDeleteTitle: (n: number) => (n === 1 ? 'Delete 1 app' : `Delete ${n} apps`),
    bulkDeleteHint: 'Their containers, deployments and routes are removed. This cannot be undone.',
    bulkConfirm: {
        deploy: {
            title: (n: number) => (n === 1 ? 'Deploy 1 app?' : `Deploy ${n} apps?`),
            hint: 'Each one gets a new deployment with its current settings.',
        },
        start: {
            title: (n: number) => (n === 1 ? 'Start 1 app?' : `Start ${n} apps?`),
            hint: 'Their containers start again from the current deployment.',
        },
        stop: {
            title: (n: number) => (n === 1 ? 'Stop 1 app?' : `Stop ${n} apps?`),
            hint: 'Their containers stop and their addresses stop answering until they are started again.',
        },
        restart: {
            title: (n: number) => (n === 1 ? 'Restart 1 app?' : `Restart ${n} apps?`),
            hint: 'Their containers restart; each is briefly unavailable.',
        },
    },
    bulkDeleteConfirm: (n: number) => (n === 1 ? 'Yes, delete 1 app' : `Yes, delete ${n} apps`),
    bulk: {
        deploy: {
            run: (n: number) => `Deploying ${n} app(s)…`,
            done: (n: number) => `${n} deployment(s) started`,
            fail: (failed: number, n: number) => `${failed} of ${n} could not be deployed`,
        },
        start: {
            run: (n: number) => `Starting ${n} app(s)…`,
            done: (n: number) => `${n} app(s) started`,
            fail: (failed: number, n: number) => `${failed} of ${n} could not be started`,
        },
        stop: {
            run: (n: number) => `Stopping ${n} app(s)…`,
            done: (n: number) => `${n} app(s) stopped`,
            fail: (failed: number, n: number) => `${failed} of ${n} could not be stopped`,
        },
        restart: {
            run: (n: number) => `Restarting ${n} app(s)…`,
            done: (n: number) => `${n} app(s) restarted`,
            fail: (failed: number, n: number) => `${failed} of ${n} could not be restarted`,
        },
        delete: {
            run: (n: number) => `Deleting ${n} app(s)…`,
            done: (n: number) => `${n} app(s) deleted`,
            fail: (failed: number, n: number) => `${failed} of ${n} could not be deleted`,
        },
    },
};

export const fr: typeof en = {
    databasesIntro:
        'Instances de ce projet avec leurs bases de données et leur état actuel. Ouvrez une instance pour gérer les bases, utilisateurs et droits.',
    what: 'projet',
    back: '← Projets',
    newApp: 'Nouvelle application',
    apps: 'Applications',
    appCount: (n) => (n === 1 ? '1 application' : `${n} applications`),
    appsWhat: 'applications',
    emptyTitle: 'Aucune application dans ce projet pour le moment.',
    emptyHint:
        "Une application exécute un conteneur, à partir d'une image prête ou construite depuis un dépôt Git. Ajoutez-lui un domaine et elle est servie en HTTPS.",
    port: (port) => `port ${port}`,
    containerPort: 'Port du conteneur',
    nameTitle: 'Lettres minuscules, chiffres et tirets',
    portHint:
        "Le port est celui sur lequel le conteneur écoute ; il n'est pas publié sur le serveur. Rien ne s'exécute avant le déploiement.",
    createApp: "Créer l'application",
    envTab: 'Environnement',
    envTitle: 'Variables partagées',
    envHint:
        'Variables utilisables par chaque app du projet. Dans une app, écrivez ${project.NOM} dans une valeur pour en utiliser une. Gardez les secrets dans chaque app : une valeur partagée peut atteindre toutes les apps. Les apps reçoivent les changements à leur prochain déploiement.',
    envInherit: 'Toutes les apps héritent de toutes ces variables',
    envInheritHint:
        'Désactivé : une app ne reçoit que celles qu’elle référence avec ${project.NOM}. Activé : chaque app les reçoit toutes ; une variable définie par l’app l’emporte.',
    settingsTitle: 'Paramètres du projet',
    deleteBlocked: 'Supprimez les applications de ce projet avant de le supprimer.',
    deleteWarning: "La suppression d'un projet est irréversible.",
    deleteProject: 'Supprimer le projet',
    selectAll: 'Tout sélectionner',
    selectApp: (name) => `Sélectionner ${name}`,
    selected: (n) => (n === 1 ? '1 sélectionnée' : `${n} sélectionnées`),
    bulkDelete: 'Supprimer',
    selectedLabel: 'sélectionnées',
    clearSelection: 'Effacer la sélection',
    bulkActions: 'Actions pour les applications sélectionnées',
    bulkDeleteTitle: (n) => (n === 1 ? 'Supprimer 1 application' : `Supprimer ${n} applications`),
    bulkDeleteHint: 'Leurs conteneurs, déploiements et routes sont supprimés. Cette action est irréversible.',
    bulkConfirm: {
        deploy: {
            title: (n) => (n === 1 ? 'Déployer 1 application ?' : `Déployer ${n} applications ?`),
            hint: 'Chacune reçoit un nouveau déploiement avec ses paramètres actuels.',
        },
        start: {
            title: (n) => (n === 1 ? 'Démarrer 1 application ?' : `Démarrer ${n} applications ?`),
            hint: 'Leurs conteneurs redémarrent depuis le déploiement actuel.',
        },
        stop: {
            title: (n) => (n === 1 ? 'Arrêter 1 application ?' : `Arrêter ${n} applications ?`),
            hint: "Leurs conteneurs s'arrêtent et leurs adresses ne répondent plus jusqu'au prochain démarrage.",
        },
        restart: {
            title: (n) => (n === 1 ? 'Redémarrer 1 application ?' : `Redémarrer ${n} applications ?`),
            hint: 'Leurs conteneurs redémarrent ; chacune est brièvement indisponible.',
        },
    },
    bulkDeleteConfirm: (n) => (n === 1 ? 'Oui, supprimer 1 application' : `Oui, supprimer ${n} applications`),
    bulk: {
        deploy: {
            run: (n) => `Déploiement de ${n} application(s)…`,
            done: (n) => `${n} déploiement(s) lancé(s)`,
            fail: (failed, n) => `${failed} sur ${n} n'ont pas pu être déployées`,
        },
        start: {
            run: (n) => `Démarrage de ${n} application(s)…`,
            done: (n) => `${n} application(s) démarrée(s)`,
            fail: (failed, n) => `${failed} sur ${n} n'ont pas pu être démarrées`,
        },
        stop: {
            run: (n) => `Arrêt de ${n} application(s)…`,
            done: (n) => `${n} application(s) arrêtée(s)`,
            fail: (failed, n) => `${failed} sur ${n} n'ont pas pu être arrêtées`,
        },
        restart: {
            run: (n) => `Redémarrage de ${n} application(s)…`,
            done: (n) => `${n} application(s) redémarrée(s)`,
            fail: (failed, n) => `${failed} sur ${n} n'ont pas pu être redémarrées`,
        },
        delete: {
            run: (n) => `Suppression de ${n} application(s)…`,
            done: (n) => `${n} application(s) supprimée(s)`,
            fail: (failed, n) => `${failed} sur ${n} n'ont pas pu être supprimées`,
        },
    },
};

export const ar: typeof en = {
    databasesIntro:
        'نسخ قواعد البيانات التابعة لهذا المشروع مع قواعد بياناتها وحالتها الحالية. افتح نسخة لإدارة قواعد البيانات والمستخدمين والصلاحيات.',
    what: 'المشروع',
    back: '→ المشاريع',
    newApp: 'تطبيق جديد',
    apps: 'التطبيقات',
    appCount: (n) => (n === 1 ? 'تطبيق واحد' : `${n} تطبيقات`),
    appsWhat: 'التطبيقات',
    emptyTitle: 'لا توجد تطبيقات في هذا المشروع بعد.',
    emptyHint: 'التطبيق يشغّل حاوية واحدة، من صورة جاهزة أو مبنية من مستودع Git. أضف إليه نطاقًا فيُقدَّم عبر HTTPS.',
    port: (port) => `المنفذ ${port}`,
    containerPort: 'منفذ الحاوية',
    nameTitle: 'أحرف لاتينية صغيرة وأرقام وشرطات',
    portHint: 'المنفذ هو الذي تستمع عليه الحاوية؛ ولا يُفتح على الخادم. لا شيء يعمل قبل أن تنشر.',
    createApp: 'إنشاء التطبيق',
    envTab: 'البيئة',
    envTitle: 'متغيرات مشتركة',
    envHint:
        'متغيرات يمكن لكل تطبيق في المشروع استخدامها. في التطبيق، اكتب ${project.NAME} في قيمة لاستخدام أحدها. احتفظ بالأسرار في كل تطبيق: القيمة المشتركة قد تصل إلى كل التطبيقات. تصل التغييرات إلى التطبيقات في نشرها التالي.',
    envInherit: 'كل التطبيقات ترث كل هذه المتغيرات',
    envInheritHint:
        'معطّل: لا يحصل التطبيق إلا على ما يشير إليه بـ ${project.NAME}. مفعّل: يحصل كل تطبيق عليها كلها، وتغلب قيمة التطبيق نفسه.',
    settingsTitle: 'إعدادات المشروع',
    deleteBlocked: 'احذف تطبيقات هذا المشروع قبل حذفه.',
    deleteWarning: 'لا يمكن التراجع عن حذف المشروع.',
    deleteProject: 'حذف المشروع',
    selectAll: 'تحديد الكل',
    selectApp: (name) => `تحديد ${name}`,
    selected: (n) => `المحدد: ${n}`,
    bulkDelete: 'حذف',
    selectedLabel: 'محدد',
    clearSelection: 'إلغاء التحديد',
    bulkActions: 'إجراءات على التطبيقات المحددة',
    bulkDeleteTitle: (n) => `حذف التطبيقات (${n})`,
    bulkDeleteHint: 'تُحذف حاوياتها وعمليات نشرها ومساراتها. لا يمكن التراجع عن ذلك.',
    bulkConfirm: {
        deploy: { title: (n) => `نشر التطبيقات (${n})؟`, hint: 'يحصل كل تطبيق على عملية نشر جديدة بإعداداته الحالية.' },
        start: { title: (n) => `تشغيل التطبيقات (${n})؟`, hint: 'تعمل حاوياتها من جديد انطلاقًا من النشر الحالي.' },
        stop: { title: (n) => `إيقاف التطبيقات (${n})؟`, hint: 'تتوقف حاوياتها ولا تستجيب عناوينها حتى تُشغَّل من جديد.' },
        restart: {
            title: (n) => `إعادة تشغيل التطبيقات (${n})؟`,
            hint: 'تُعاد تشغيل حاوياتها؛ يتوقف كل تطبيق لفترة وجيزة.',
        },
    },
    bulkDeleteConfirm: (n) => `نعم، احذف التطبيقات (${n})`,
    bulk: {
        deploy: {
            run: (n) => `جارٍ نشر التطبيقات (${n})…`,
            done: (n) => `بدأ النشر (${n})`,
            fail: (failed, n) => `تعذّر نشر ${failed} من ${n}`,
        },
        start: {
            run: (n) => `جارٍ تشغيل التطبيقات (${n})…`,
            done: (n) => `تم تشغيل التطبيقات (${n})`,
            fail: (failed, n) => `تعذّر تشغيل ${failed} من ${n}`,
        },
        stop: {
            run: (n) => `جارٍ إيقاف التطبيقات (${n})…`,
            done: (n) => `تم إيقاف التطبيقات (${n})`,
            fail: (failed, n) => `تعذّر إيقاف ${failed} من ${n}`,
        },
        restart: {
            run: (n) => `جارٍ إعادة تشغيل التطبيقات (${n})…`,
            done: (n) => `تمت إعادة تشغيل التطبيقات (${n})`,
            fail: (failed, n) => `تعذّرت إعادة تشغيل ${failed} من ${n}`,
        },
        delete: {
            run: (n) => `جارٍ حذف التطبيقات (${n})…`,
            done: (n) => `تم حذف التطبيقات (${n})`,
            fail: (failed, n) => `تعذّر حذف ${failed} من ${n}`,
        },
    },
};

export const es: typeof en = {
    databasesIntro:
        'Instancias de este proyecto con sus bases de datos y estado actual. Abre una instancia para gestionar bases de datos, usuarios y permisos.',
    what: 'proyecto',
    back: '← Proyectos',
    newApp: 'Nueva aplicación',
    apps: 'Aplicaciones',
    appCount: (n) => (n === 1 ? '1 aplicación' : `${n} aplicaciones`),
    appsWhat: 'aplicaciones',
    emptyTitle: 'Aún no hay aplicaciones en este proyecto.',
    emptyHint:
        'Una aplicación ejecuta un contenedor, a partir de una imagen lista o compilada desde un repositorio Git. Añádele un dominio y se sirve por HTTPS.',
    port: (port) => `puerto ${port}`,
    containerPort: 'Puerto del contenedor',
    nameTitle: 'Letras minúsculas, dígitos y guiones',
    portHint:
        'El puerto es aquel en el que escucha el contenedor; no se publica en el servidor. Nada se ejecuta hasta que despliegues.',
    createApp: 'Crear aplicación',
    envTab: 'Entorno',
    envTitle: 'Variables compartidas',
    envHint:
        'Variables que cualquier app del proyecto puede usar. En una app, escribe ${project.NOMBRE} en un valor para usar una. Guarda los secretos en cada app: un valor compartido puede llegar a todas. Las apps reciben los cambios en su siguiente despliegue.',
    envInherit: 'Todas las apps heredan todas estas variables',
    envInheritHint:
        'Desactivado: una app solo recibe las que referencia con ${project.NOMBRE}. Activado: cada app las recibe todas; una variable que la app define gana.',
    settingsTitle: 'Ajustes del proyecto',
    deleteBlocked: 'Elimina las aplicaciones de este proyecto antes de eliminarlo.',
    deleteWarning: 'Eliminar un proyecto no se puede deshacer.',
    deleteProject: 'Eliminar proyecto',
    selectAll: 'Seleccionar todo',
    selectApp: (name) => `Seleccionar ${name}`,
    selected: (n) => (n === 1 ? '1 seleccionada' : `${n} seleccionadas`),
    bulkDelete: 'Eliminar',
    selectedLabel: 'seleccionadas',
    clearSelection: 'Quitar la selección',
    bulkActions: 'Acciones para las aplicaciones seleccionadas',
    bulkDeleteTitle: (n) => (n === 1 ? 'Eliminar 1 aplicación' : `Eliminar ${n} aplicaciones`),
    bulkDeleteHint: 'Se eliminan sus contenedores, despliegues y rutas. No se puede deshacer.',
    bulkConfirm: {
        deploy: {
            title: (n) => (n === 1 ? '¿Desplegar 1 aplicación?' : `¿Desplegar ${n} aplicaciones?`),
            hint: 'Cada una recibe un nuevo despliegue con su configuración actual.',
        },
        start: {
            title: (n) => (n === 1 ? '¿Iniciar 1 aplicación?' : `¿Iniciar ${n} aplicaciones?`),
            hint: 'Sus contenedores vuelven a arrancar desde el despliegue actual.',
        },
        stop: {
            title: (n) => (n === 1 ? '¿Detener 1 aplicación?' : `¿Detener ${n} aplicaciones?`),
            hint: 'Sus contenedores se detienen y sus direcciones dejan de responder hasta que se inicien de nuevo.',
        },
        restart: {
            title: (n) => (n === 1 ? '¿Reiniciar 1 aplicación?' : `¿Reiniciar ${n} aplicaciones?`),
            hint: 'Sus contenedores se reinician; cada una queda brevemente no disponible.',
        },
    },
    bulkDeleteConfirm: (n) => (n === 1 ? 'Sí, eliminar 1 aplicación' : `Sí, eliminar ${n} aplicaciones`),
    bulk: {
        deploy: {
            run: (n) => `Desplegando ${n} aplicación(es)…`,
            done: (n) => `${n} despliegue(s) iniciado(s)`,
            fail: (failed, n) => `${failed} de ${n} no se pudieron desplegar`,
        },
        start: {
            run: (n) => `Iniciando ${n} aplicación(es)…`,
            done: (n) => `${n} aplicación(es) iniciada(s)`,
            fail: (failed, n) => `${failed} de ${n} no se pudieron iniciar`,
        },
        stop: {
            run: (n) => `Deteniendo ${n} aplicación(es)…`,
            done: (n) => `${n} aplicación(es) detenida(s)`,
            fail: (failed, n) => `${failed} de ${n} no se pudieron detener`,
        },
        restart: {
            run: (n) => `Reiniciando ${n} aplicación(es)…`,
            done: (n) => `${n} aplicación(es) reiniciada(s)`,
            fail: (failed, n) => `${failed} de ${n} no se pudieron reiniciar`,
        },
        delete: {
            run: (n) => `Eliminando ${n} aplicación(es)…`,
            done: (n) => `${n} aplicación(es) eliminada(s)`,
            fail: (failed, n) => `${failed} de ${n} no se pudieron eliminar`,
        },
    },
};
