// What changed in each version, for the "What's new" menu of the navbar.
//
// Newest first. Add an entry at the top with every release; a few short lines a user understands,
// not the detail of Roadmap.md. `en` is required, the other languages fall back to it.
// The menu shows the first entries only (SHOWN in components/whats-new.tsx). A build whose version
// has no entry here (a `dev` build, a patch release) shows the first entry under its own version.

export type Release = {
  /** As the panel reports it, without a leading "v". */
  version: string
  /** Release day, YYYY-MM-DD; left out while the version is not released. */
  date?: string
  changes: { en: string[]; fr?: string[]; ar?: string[]; es?: string[] }
}

export const changelog: Release[] = [
  {
    version: '0.68.0',
    date: '2026-12-30',
    changes: {
      en: [
        'Several owners: an owner can make another member an owner too. Nobody but the original owner can change or remove the original owner’s account, or hand the panel over.',
        'New Viewer role: sees apps, logs, metrics and settings, and cannot change anything, open a terminal or read secrets.',
        'Maintainers and viewers can be limited to the projects you choose, when you invite them or later under Settings → Users → Role and projects.',
        'Someone removed after handing over the panel no longer keeps an owner’s access, and maintainers can remove a project from their favorites again.',
        'The Backup page lists the panel, every database server and every app volume, each with its last result and a warning when it is not backed up. You can back up and add an S3 connection from there, and times are also shown on your own clock.',
        'Easier to read and to use on a phone: larger text, stronger contrast in several themes, one button for the full menu, and a title for each browser tab.',
        'Pages open faster, since each one downloads only what it needs, and many open tabs no longer slow the panel down.',
      ],
      fr: [
        'Plusieurs propriétaires : un propriétaire peut rendre un autre membre propriétaire. Seul le propriétaire d’origine peut modifier ou retirer son propre compte et céder le panneau.',
        'Nouveau rôle Lecteur : il voit les applications, les journaux, les métriques et les paramètres, sans pouvoir rien modifier, ouvrir un terminal ni lire les secrets.',
        'Les mainteneurs et les lecteurs peuvent être limités aux projets que vous choisissez, à l’invitation ou plus tard dans Paramètres → Utilisateurs → Rôle et projets.',
        'Une personne retirée après avoir cédé le panneau ne garde plus l’accès d’un propriétaire, et les mainteneurs peuvent de nouveau retirer un projet de leurs favoris.',
        'La page Sauvegarde liste le panneau, chaque serveur de base de données et chaque volume d’application, avec le dernier résultat et un avertissement quand rien n’est sauvegardé. Vous pouvez y lancer une sauvegarde et ajouter une connexion S3, et les heures s’affichent aussi à votre horloge.',
        'Plus facile à lire et à utiliser sur téléphone : texte plus grand, contraste renforcé dans plusieurs thèmes, un seul bouton pour tout le menu et un titre pour chaque onglet du navigateur.',
        'Les pages s’ouvrent plus vite, car chacune ne télécharge que ce qu’il lui faut, et de nombreux onglets ouverts ne ralentissent plus le panneau.',
      ],
      ar: [
        'عدة مالكين: يستطيع المالك أن يجعل عضوًا آخر مالكًا أيضًا. ولا يستطيع أحد غير المالك الأصلي تعديل حسابه أو إزالته أو تسليم اللوحة.',
        'دور جديد «مشاهد»: يرى التطبيقات والسجلات والمقاييس والإعدادات، ولا يستطيع تغيير أي شيء أو فتح طرفية أو قراءة الأسرار.',
        'يمكن قصر مشرفي الصيانة والمشاهدين على المشاريع التي تختارها، عند الدعوة أو لاحقًا من الإعدادات ← المستخدمون ← الدور والمشاريع.',
        'من أُزيل بعد تسليم اللوحة لم يعد يحتفظ بصلاحيات المالك، وعاد بإمكان مشرفي الصيانة إزالة مشروع من المفضلة.',
        'تعرض صفحة النسخ الاحتياطي اللوحة وكل خادم قاعدة بيانات وكل وحدة تخزين لتطبيق، مع آخر نتيجة وتحذير عند عدم وجود نسخة. ويمكنك منها النسخ الآن وإضافة اتصال S3، وتظهر الأوقات بتوقيتك أيضًا.',
        'أسهل في القراءة والاستخدام على الهاتف: نص أكبر، وتباين أقوى في عدة سمات، وزر واحد للقائمة كاملة، وعنوان لكل تبويب في المتصفح.',
        'تُفتح الصفحات أسرع لأن كل صفحة تنزّل ما تحتاجه فقط، ولم تعد كثرة التبويبات المفتوحة تبطئ اللوحة.',
      ],
      es: [
        'Varios propietarios: un propietario puede hacer propietario a otro miembro. Solo el propietario original puede cambiar o quitar su propia cuenta y ceder el panel.',
        'Nuevo rol Lector: ve las apps, los registros, las métricas y los ajustes, y no puede cambiar nada, abrir un terminal ni leer secretos.',
        'Los mantenedores y los lectores se pueden limitar a los proyectos que elijas, al invitarlos o después en Ajustes → Usuarios → Rol y proyectos.',
        'Quien se quitó después de ceder el panel ya no conserva el acceso de propietario, y los mantenedores pueden volver a quitar un proyecto de sus favoritos.',
        'La página de copias de seguridad muestra el panel, cada servidor de base de datos y cada volumen de app, con el último resultado y un aviso cuando no hay copia. Desde ahí puedes hacer una copia y añadir una conexión S3, y las horas se muestran también en tu reloj.',
        'Más fácil de leer y de usar en el teléfono: texto más grande, más contraste en varios temas, un solo botón para todo el menú y un título para cada pestaña del navegador.',
        'Las páginas se abren más rápido, porque cada una descarga solo lo que necesita, y tener muchas pestañas abiertas ya no ralentiza el panel.',
      ],
    },
  },
  {
    version: '0.67.0',
    date: '2026-12-29',
    changes: {
      en: [
        'New apps are deployed as soon as you create them, and the form asks for much less: the name follows from the image or the repository, and the port can be left empty. Everything else is under Advanced.',
        'New apps and databases of one project reach each other from the start. Other projects still cannot reach them. What you already have stays on its network. A project made before private networks keeps its old one until the owner switches it in its settings.',
        'Connect database, on an app’s Environment tab, writes the connection for you, and says what to change when a database is out of reach. Templates that need a database create it themselves.',
        'A failed deployment says why in plain words, with a button to the setting that fixes it when the cause is a common one. Failures are also shown in the app list and on the Overview.',
        'One name for each thing: a database server holds databases, and routes, hosts and addresses are all domains. An app’s settings are five sections instead of ten, and Environment is a tab of its own. Old links, the API and your references still work.',
        'The Overview shows problems and projects first, and the server in one line. On a new panel, a short checklist replaces the setup guide; you can open it from Settings → Setup checklist.',
        'The panel loads faster the first time: its main script is a third of the size to download.',
      ],
      fr: [
        'Les nouvelles applications sont déployées dès leur création, et le formulaire demande beaucoup moins : le nom vient de l’image ou du dépôt, et le port peut rester vide. Le reste est sous Avancé.',
        'Les nouvelles applications et bases de données d’un même projet se joignent dès le départ. Les autres projets ne peuvent toujours pas les joindre. Ce que vous avez déjà reste sur son réseau. Un projet créé avant les réseaux privés garde l’ancien jusqu’à ce que le propriétaire le change dans ses paramètres.',
        'Connecter une base, dans l’onglet Environnement d’une application, écrit la connexion pour vous et dit quoi changer quand une base est hors de portée. Les modèles qui ont besoin d’une base la créent eux-mêmes.',
        'Un déploiement échoué dit pourquoi en mots simples, avec un bouton vers le réglage à corriger quand la cause est courante. Les échecs s’affichent aussi dans la liste des applications et sur la vue d’ensemble.',
        'Un seul nom par chose : un serveur de base de données contient des bases de données, et les routes, hôtes et adresses sont tous des domaines. Les paramètres d’une application tiennent en cinq sections au lieu de dix, et Environnement a son propre onglet. Les anciens liens, l’API et vos références fonctionnent toujours.',
        'La vue d’ensemble montre d’abord les problèmes et les projets, et le serveur en une ligne. Sur un nouveau panneau, une courte liste remplace le guide de configuration ; ouvrez-la depuis les Paramètres.',
        'Le panneau se charge plus vite la première fois : son script principal pèse trois fois moins à télécharger.',
      ],
      ar: [
        'تُنشر التطبيقات الجديدة فور إنشائها، والنموذج يطلب أقل بكثير: يؤخذ الاسم من الصورة أو المستودع، ويمكن ترك المنفذ فارغًا. وكل ما عدا ذلك تحت «متقدم».',
        'تتصل التطبيقات وقواعد البيانات الجديدة في المشروع الواحد ببعضها منذ البداية، وتبقى المشاريع الأخرى غير قادرة على الوصول إليها. ما لديك الآن يبقى على شبكته. والمشروع المُنشأ قبل الشبكات الخاصة يحتفظ بشبكته القديمة حتى يغيّرها المالك من إعداداته.',
        'ربط قاعدة بيانات، في تبويب البيئة الخاص بالتطبيق، يكتب الاتصال عنك، ويخبرك بما يجب تغييره حين يتعذر الوصول إلى قاعدة بيانات. والقوالب التي تحتاج إلى قاعدة بيانات تنشئها بنفسها.',
        'يوضح النشر الفاشل السبب بكلمات بسيطة، مع زر يقود إلى الإعداد الذي يصلحه حين يكون السبب شائعًا. وتظهر حالات الفشل أيضًا في قائمة التطبيقات وفي النظرة العامة.',
        'اسم واحد لكل شيء: خادم قاعدة البيانات يحتوي على قواعد بيانات، والمسارات والمضيفات والعناوين كلها نطاقات. إعدادات التطبيق خمسة أقسام بدل عشرة، وللبيئة تبويبها الخاص. وتبقى الروابط القديمة وواجهة API ومراجعك تعمل.',
        'تعرض النظرة العامة المشكلات والمشاريع أولًا، والخادم في سطر واحد. وفي اللوحة الجديدة تحل قائمة قصيرة محل دليل الإعداد، ويمكنك فتحها من الإعدادات.',
        'تُحمَّل اللوحة أسرع في المرة الأولى: حجم تنزيل ملفها الرئيسي صار الثلث.',
      ],
      es: [
        'Las apps nuevas se despliegan en cuanto las creas, y el formulario pide mucho menos: el nombre sale de la imagen o del repositorio, y el puerto puede quedar vacío. Todo lo demás está en Avanzado.',
        'Las apps y bases de datos nuevas de un mismo proyecto se alcanzan entre sí desde el principio. Los demás proyectos siguen sin poder alcanzarlas. Lo que ya tienes se queda en su red. Un proyecto creado antes de las redes privadas conserva la antigua hasta que el propietario la cambie en sus ajustes.',
        'Conectar base de datos, en la pestaña Entorno de una app, escribe la conexión por ti y dice qué cambiar cuando una base está fuera de alcance. Las plantillas que necesitan una base de datos la crean ellas mismas.',
        'Un despliegue fallido dice por qué con palabras sencillas, con un botón al ajuste que lo arregla cuando la causa es común. Los fallos también se ven en la lista de apps y en el resumen.',
        'Un solo nombre para cada cosa: un servidor de bases de datos contiene bases de datos, y las rutas, hosts y direcciones son todos dominios. Los ajustes de una app son cinco secciones en lugar de diez, y Entorno tiene su propia pestaña. Los enlaces antiguos, la API y tus referencias siguen funcionando.',
        'El resumen muestra primero los problemas y los proyectos, y el servidor en una línea. En un panel nuevo, una lista corta sustituye a la guía de configuración; ábrela desde los Ajustes.',
        'El panel carga más rápido la primera vez: su script principal ocupa un tercio al descargarlo.',
      ],
    },
  },
  {
    version: '0.66.3',
    date: '2026-12-29',
    changes: {
      en: [
        'Deployments no longer fail with “all predefined address pools have been fully subnetted” on servers with about 30 networks or more. When Docker has no address range left, the panel picks a free one itself. Deploy the apps that failed again.',
        'In Arabic, references like ${db.main.URL} are shown the right way round.',
      ],
      fr: [
        'Les déploiements n’échouent plus avec « all predefined address pools have been fully subnetted » sur les serveurs qui ont une trentaine de réseaux ou plus. Quand Docker n’a plus de plage d’adresses, le panneau en choisit une libre lui-même. Redéployez les applications qui ont échoué.',
        'En arabe, les références comme ${db.main.URL} s’affichent dans le bon sens.',
      ],
      ar: [
        'لم تعد عمليات النشر تفشل بالخطأ \u2066“all predefined address pools have been fully subnetted”\u2069 على الخوادم التي فيها نحو 30 شبكة أو أكثر. حين لا يبقى لدى Docker نطاق عناوين، تختار اللوحة نطاقًا حرًا بنفسها. أعد نشر التطبيقات التي فشلت.',
        'تظهر المراجع مثل \u2066${db.main.URL}\u2069 بالاتجاه الصحيح في العربية.',
      ],
      es: [
        'Los despliegues ya no fallan con «all predefined address pools have been fully subnetted» en servidores con unas 30 redes o más. Cuando a Docker no le quedan rangos de direcciones, el panel elige uno libre él mismo. Vuelve a desplegar las aplicaciones que fallaron.',
        'En árabe, las referencias como ${db.main.URL} se muestran en el sentido correcto.',
      ],
    },
  },
  {
    version: '0.66.2',
    date: '2026-12-29',
    changes: {
      en: [
        'Two databases that the same apps can see can no longer have the same name. If you already have such a pair, rename one of them in its Settings → Name, then give the apps that use it the new reference.',
        'Each database of an instance has its own reference, like ${db.main.shop.URL} for the database shop of the instance main. Copy it from the Connection tab. ${db.main.URL} still means the first one.',
      ],
      fr: [
        'Deux bases de données visibles des mêmes applications ne peuvent plus avoir le même nom. Si vous avez déjà deux bases dans ce cas, renommez-en une dans ses Paramètres → Nom, puis donnez la nouvelle référence aux applications qui l’utilisent.',
        'Chaque base de données d’une instance a sa propre référence, comme ${db.main.shop.URL} pour la base shop de l’instance main. Copiez-la depuis l’onglet Connexion. ${db.main.URL} désigne toujours la première.',
      ],
      ar: [
        'لم يعد ممكنًا أن تحمل قاعدتا بيانات تراهما التطبيقات نفسها الاسم نفسه. إن كان لديك قاعدتان كهاتين، فأعد تسمية إحداهما من الإعدادات ← الاسم، ثم أعطِ التطبيقات التي تستخدمها المرجع الجديد.',
        'لكل قاعدة بيانات في المثيل مرجعها الخاص، مثل \u2066${db.main.shop.URL}\u2069 لقاعدة البيانات shop في المثيل main. انسخه من تبويب الاتصال. ويبقى \u2066${db.main.URL}\u2069 للقاعدة الأولى.',
      ],
      es: [
        'Dos bases de datos visibles para las mismas aplicaciones ya no pueden tener el mismo nombre. Si ya tienes dos así, cambia el nombre de una en sus Ajustes → Nombre y da la nueva referencia a las aplicaciones que la usan.',
        'Cada base de datos de una instancia tiene su propia referencia, como ${db.main.shop.URL} para la base shop de la instancia main. Cópiala desde la pestaña Conexión. ${db.main.URL} sigue siendo la primera.',
      ],
    },
  },
  {
    version: '0.66.1',
    date: '2026-12-29',
    changes: {
      en: [
        'Remote CLI: after dokyr login, the browser no longer sometimes shows a connection error although the sign-in worked. Build the CLI again with make cli to get this; the panel itself does not change.',
      ],
      fr: [
        'CLI distante : après dokyr login, le navigateur n’affiche plus parfois une erreur de connexion alors que la connexion a réussi. Recompilez la CLI avec make cli pour en profiter ; le panneau lui-même ne change pas.',
      ],
      ar: [
        'واجهة الأوامر عن بُعد: بعد dokyr login لم يعد المتصفح يعرض أحيانًا خطأ في الاتصال رغم نجاح تسجيل الدخول. أعد بناء واجهة الأوامر بالأمر make cli للحصول على ذلك؛ اللوحة نفسها لا تتغير.',
      ],
      es: [
        'CLI remota: después de dokyr login, el navegador ya no muestra a veces un error de conexión aunque el inicio de sesión haya funcionado. Vuelve a compilar la CLI con make cli para tenerlo; el panel en sí no cambia.',
      ],
    },
  },
  {
    version: '0.66.0',
    date: '2026-12-28',
    changes: {
      en: [
        'Deploy on push for every Git app: the panel follows the branch itself, with no webhook to add, for public repositories, GitLab and deploy keys too. It is on for new apps; for the Git apps you already have, turn it on in Settings → Webhook.',
        'New apps have their deploy webhook ready, and an image without a tag deploys when latest is pushed to the built-in registry.',
        'GitLab: let the panel make the push webhooks itself, so that a push deploys at once. Turn it on in Git connections, with an access token that has the api scope. The panel removes a webhook when no app needs it any more.',
      ],
      fr: [
        'Déploiement au push pour toutes les apps Git : le panneau suit la branche lui-même, sans webhook à ajouter, aussi pour les dépôts publics, GitLab et les clés de déploiement. Il est activé pour les nouvelles apps ; pour vos apps Git existantes, activez-le dans Paramètres → Webhook.',
        'Les nouvelles apps ont leur webhook de déploiement prêt, et une image sans tag se déploie quand latest est poussé vers le registre intégré.',
        'GitLab : laissez le panneau créer lui-même les webhooks de push, pour qu’un push se déploie aussitôt. Activez-le dans Connexions Git, avec un jeton d’accès qui a la portée api. Le panneau retire un webhook quand plus aucune app n’en a besoin.',
      ],
      ar: [
        'النشر عند الدفع لكل تطبيقات Git: تتابع اللوحة الفرع بنفسها دون إضافة webhook، حتى للمستودعات العامة وGitLab ومفاتيح النشر. وهو مفعّل للتطبيقات الجديدة؛ أما تطبيقات Git الموجودة لديك ففعّله من الإعدادات ← Webhook.',
        'للتطبيقات الجديدة webhook نشر جاهز، والصورة بلا وسم تُنشر عند دفع latest إلى السجل المدمج.',
        'GitLab: دع اللوحة تنشئ webhooks الدفع بنفسها ليُنشر كل دفع فورًا. فعّل ذلك من اتصالات Git برمز وصول له الصلاحية api. تزيل اللوحة الـ webhook حين لا يحتاجه أي تطبيق.',
      ],
      es: [
        'Despliegue al hacer push para todas las apps Git: el panel sigue la rama por sí mismo, sin añadir un webhook, también con repositorios públicos, GitLab y claves de despliegue. Está activado en las apps nuevas; en las apps Git que ya tienes, actívalo en Ajustes → Webhook.',
        'Las apps nuevas tienen listo su webhook de despliegue, y una imagen sin tag se despliega cuando se sube latest al registro integrado.',
        'GitLab: deja que el panel cree él mismo los webhooks de push, para que un push se despliegue al momento. Actívalo en Conexiones Git, con un token de acceso que tenga el scope api. El panel quita un webhook cuando ninguna app lo necesita.',
      ],
    },
  },
  {
    version: '0.65.0',
    date: '2026-12-27',
    changes: {
      en: [
        'Environment variable names can have dots and dashes, like discovery.type for Elasticsearch, in apps, projects and imports. At build time only your own Dockerfile gets them. A ${project.NAME} reference with such a name now stops the deployment if the project variable does not exist.',
        'Live logs no longer say that the container stopped when only the panel restarts.',
      ],
      fr: [
        'Les noms de variables d’environnement peuvent contenir des points et des tirets, comme discovery.type pour Elasticsearch, dans les applications, les projets et les imports. Au build, seul votre propre Dockerfile les reçoit. Une référence ${project.NOM} avec un tel nom arrête maintenant le déploiement si la variable du projet n’existe pas.',
        'Les logs en direct n’indiquent plus que le conteneur s’est arrêté quand seul le panneau redémarre.',
      ],
      ar: [
        'يمكن أن تحتوي أسماء متغيرات البيئة على نقاط وشرطات، مثل discovery.type في Elasticsearch، في التطبيقات والمشاريع وعمليات الاستيراد. أثناء البناء لا يتلقاها إلا ملف Dockerfile الخاص بك. والمرجع \u2066${project.NAME}\u2069 الذي يحمل اسمًا كهذا يوقف النشر الآن إذا لم يكن متغير المشروع موجودًا.',
        'لم تعد السجلات المباشرة تقول إن الحاوية توقفت عندما يُعاد تشغيل اللوحة فقط.',
      ],
      es: [
        'Los nombres de las variables de entorno pueden llevar puntos y guiones, como discovery.type en Elasticsearch, en apps, proyectos e importaciones. Durante el build solo los recibe tu propio Dockerfile. Una referencia ${project.NOMBRE} con un nombre así ahora detiene el despliegue si la variable del proyecto no existe.',
        'Los logs en vivo ya no dicen que el contenedor se detuvo cuando solo se reinicia el panel.',
      ],
    },
  },
  {
    version: '0.64.0',
    date: '2026-12-26',
    changes: {
      en: [
        'Apps can run as a chosen user and with extra groups (Settings, General). A Compose file’s user and group_add are now kept, so Jenkins and similar apps can use a mounted Docker socket.',
      ],
      fr: [
        'Une application peut tourner avec un utilisateur choisi et des groupes supplémentaires (Paramètres, Général). Les clés user et group_add d’un fichier Compose sont maintenant gardées : Jenkins et les applications semblables peuvent utiliser un socket Docker monté.',
      ],
      ar: [
        'يمكن تشغيل التطبيق بمستخدم محدد ومع مجموعات إضافية (الإعدادات، عام). ويُحتفظ الآن بالمفتاحين user وgroup_add من ملف Compose، فيستطيع Jenkins والتطبيقات المشابهة استخدام مقبس Docker موصول.',
      ],
      es: [
        'Una app puede ejecutarse con un usuario elegido y con grupos adicionales (Ajustes, General). Las claves user y group_add de un archivo Compose ahora se conservan, así que Jenkins y apps parecidas pueden usar un socket de Docker montado.',
      ],
    },
  },
  {
    version: '0.63.0',
    date: '2026-12-26',
    changes: {
      en: [
        'Databases now offers MySQL 9.7 and 8.4, with users, backups, Adminer and a public port like PostgreSQL and MariaDB.',
        'Move to Databases now works for apps that run MySQL or MariaDB: it copies the data into a new managed database. The app is only read, and stays until you delete it. MySQL and MariaDB databases of Dokploy can be copied too.',
      ],
      fr: [
        'Bases de données propose maintenant MySQL 9.7 et 8.4, avec utilisateurs, sauvegardes, Adminer et port public, comme PostgreSQL et MariaDB.',
        'Passer dans Bases de données fonctionne maintenant pour les applications qui font tourner MySQL ou MariaDB : les données sont copiées dans une nouvelle base gérée. L’application est seulement lue, et reste là jusqu’à ce que vous la supprimiez. Les bases MySQL et MariaDB de Dokploy peuvent aussi être copiées.',
      ],
      ar: [
        'تتيح قواعد البيانات الآن MySQL 9.7 و8.4 مع المستخدمين والنسخ الاحتياطية وAdminer ومنفذ عام، مثل PostgreSQL وMariaDB.',
        'يعمل زر نقل إلى قواعد البيانات الآن مع التطبيقات التي تشغّل MySQL أو MariaDB: ينسخ البيانات إلى قاعدة مُدارة جديدة. يُقرأ التطبيق فقط ويبقى حتى تحذفه. ويمكن أيضًا نسخ قواعد MySQL وMariaDB من Dokploy.',
      ],
      es: [
        'Bases de datos ofrece ahora MySQL 9.7 y 8.4, con usuarios, copias de seguridad, Adminer y puerto público, como PostgreSQL y MariaDB.',
        'Pasar a Bases de datos funciona ahora con las apps que ejecutan MySQL o MariaDB: copia los datos a una nueva base gestionada. La app solo se lee, y se queda hasta que la elimines. También se pueden copiar las bases MySQL y MariaDB de Dokploy.',
      ],
    },
  },
  {
    version: '0.62.0',
    date: '2026-12-25',
    changes: {
      en: [
        'One database for several projects: turn on Accessible from all projects in a database’s Settings, and apps in every project of your team can use its references. Apps keep their own networks and stay isolated from each other. For admins and owners.',
      ],
      fr: [
        'Une base pour plusieurs projets : activez Accessible depuis tous les projets dans les paramètres d’une base, et les applications de tous les projets de l’équipe peuvent utiliser ses références. Elles gardent leur propre réseau et restent isolées les unes des autres. Pour les administrateurs et les propriétaires.',
      ],
      ar: [
        'قاعدة بيانات واحدة لعدة مشاريع: فعّل «متاحة من جميع المشاريع» في إعدادات قاعدة البيانات، لتستخدم تطبيقات جميع مشاريع فريقك مراجعها. يحتفظ كل تطبيق بشبكته وتبقى التطبيقات معزولة بعضها عن بعض. للمديرين والمالكين.',
      ],
      es: [
        'Una base de datos para varios proyectos: activa Accesible desde todos los proyectos en los ajustes de una base, y las aplicaciones de todos los proyectos del equipo podrán usar sus referencias. Conservan su propia red y siguen aisladas entre sí. Para administradores y propietarios.',
      ],
    },
  },
  {
    version: '0.61.0',
    date: '2026-12-25',
    changes: {
      en: [
        'Migrations: import the Compose stacks of Dokploy. Each service becomes an app, stopped, on the volumes the stack already has, with its variables, ports and domains. Read its notes before you deploy it.',
        'Favorite projects: click the star of a project to list it first in the sidebar. Your favorites are yours alone.',
      ],
      fr: [
        'Migrations : importez les stacks Compose de Dokploy. Chaque service devient une application, à l’arrêt, sur les volumes que la stack a déjà, avec ses variables, ses ports et ses domaines. Lisez ses remarques avant de la déployer.',
        'Projets favoris : cliquez sur l’étoile d’un projet pour l’afficher en premier dans la barre latérale. Vos favoris ne concernent que vous.',
      ],
      ar: [
        'الترحيل: استورد حزم Compose من Dokploy. تصبح كل خدمة تطبيقًا متوقفًا على وحدات التخزين التي تملكها الحزمة بالفعل، مع متغيراتها ومنافذها ونطاقاتها. اقرأ ملاحظاتها قبل نشرها.',
        'المشاريع المفضلة: انقر على نجمة المشروع ليظهر أولًا في الشريط الجانبي. مفضلتك تخصك وحدك.',
      ],
      es: [
        'Migraciones: importa los stacks Compose de Dokploy. Cada servicio se convierte en una aplicación, detenida, sobre los volúmenes que el stack ya tiene, con sus variables, puertos y dominios. Lee sus notas antes de desplegarla.',
        'Proyectos favoritos: haz clic en la estrella de un proyecto para verlo primero en la barra lateral. Tus favoritos son solo tuyos.',
      ],
    },
  },
  {
    version: '0.60.0',
    date: '2026-12-24',
    changes: {
      en: [
        'Migrations: import several Dokploy services at once. Check them, press Import in the bar at the bottom, and choose the project they all go into. They arrive stopped, and Dokploy keeps running.',
        'Migrations now hides the services already imported or copied. Clear Only not imported to see them again, for example to add their domains.',
      ],
      fr: [
        'Migrations : importez plusieurs services Dokploy à la fois. Cochez-les, cliquez sur Importer dans la barre du bas et choisissez le projet qui les reçoit tous. Ils arrivent à l’arrêt, et Dokploy continue de tourner.',
        'Migrations masque maintenant les services déjà importés ou copiés. Décochez Seulement les non importés pour les revoir, par exemple pour ajouter leurs domaines.',
      ],
      ar: [
        'الترحيل: استورد عدة خدمات من Dokploy دفعة واحدة. حددها، واضغط استيراد في الشريط السفلي، واختر المشروع الذي تذهب إليه جميعًا. تصل متوقفة ويستمر Dokploy في العمل.',
        'تُخفي صفحة الترحيل الآن الخدمات المستوردة أو المنسوخة بالفعل. ألغِ تحديد «غير المستوردة فقط» لعرضها من جديد، لإضافة نطاقاتها مثلًا.',
      ],
      es: [
        'Migraciones: importa varios servicios de Dokploy a la vez. Márcalos, pulsa Importar en la barra inferior y elige el proyecto al que van todos. Llegan detenidos, y Dokploy sigue funcionando.',
        'Migraciones oculta ahora los servicios ya importados o copiados. Desmarca Solo sin importar para volver a verlos, por ejemplo para añadir sus dominios.',
      ],
    },
  },
  {
    version: '0.59.0',
    date: '2026-12-24',
    changes: {
      en: [
        'Move apps to another project: select them in their project, then Move to project. Domains, volumes and deployments follow, and running apps keep running. Redeploy those that say “Changes not deployed”.',
        'Databases now offers Redis 8 and 7, and PostgreSQL 16 to 18 with pgvector. Backups, Adminer and a public port are not available for Redis.',
        'An app that runs PostgreSQL, pgvector or Redis has a Move to Databases button: it copies the data into a new managed database. The app is only read, and stays until you delete it.',
        'Migrations: choose the project with each import, copy pgvector and Redis databases too, and enter the Dokploy API key only once. The key stays in the browser tab’s memory until you reload it or sign out.',
      ],
      fr: [
        'Déplacez des applications vers un autre projet : sélectionnez-les dans leur projet, puis Changer de projet. Domaines, volumes et déploiements suivent, et les applications en marche continuent de tourner. Redéployez celles qui indiquent « Modifications non déployées ».',
        'Bases de données propose maintenant Redis 8 et 7, et PostgreSQL 16 à 18 avec pgvector. Les sauvegardes, Adminer et le port public ne sont pas disponibles pour Redis.',
        'Une application qui fait tourner PostgreSQL, pgvector ou Redis a un bouton Passer dans Bases de données : il copie les données dans une nouvelle base gérée. L’application est seulement lue, et reste là jusqu’à ce que vous la supprimiez.',
        'Migrations : choisissez le projet à chaque import, copiez aussi les bases pgvector et Redis, et ne saisissez la clé API de Dokploy qu’une fois. Elle reste en mémoire dans l’onglet jusqu’au rechargement ou à la déconnexion.',
      ],
      ar: [
        'انقل التطبيقات إلى مشروع آخر: حددها في مشروعها ثم اختر نقل إلى مشروع. تنتقل معها النطاقات ووحدات التخزين وعمليات النشر، وتستمر التطبيقات العاملة. أعد نشر التي تعرض «تغييرات غير منشورة».',
        'تتيح قواعد البيانات الآن Redis 8 و7، وPostgreSQL من 16 إلى 18 مع pgvector. لا تتوفر لـ Redis النسخ الاحتياطية ولا Adminer ولا منفذ عام.',
        'للتطبيق الذي يشغّل PostgreSQL أو pgvector أو Redis زر نقل إلى قواعد البيانات: ينسخ البيانات إلى قاعدة مُدارة جديدة. يُقرأ التطبيق فقط ويبقى حتى تحذفه.',
        'الترحيل: اختر المشروع مع كل استيراد، وانسخ قواعد pgvector وRedis أيضًا، وأدخل مفتاح API الخاص بـ Dokploy مرة واحدة فقط. يبقى المفتاح في ذاكرة علامة التبويب حتى إعادة تحميلها أو تسجيل الخروج.',
      ],
      es: [
        'Mueve apps a otro proyecto: selecciónalas en su proyecto y elige Mover a proyecto. Dominios, volúmenes y despliegues las acompañan, y las apps en marcha siguen funcionando. Vuelve a desplegar las que indiquen «Cambios sin desplegar».',
        'Bases de datos ofrece ahora Redis 8 y 7, y PostgreSQL 16 a 18 con pgvector. Las copias de seguridad, Adminer y el puerto público no están disponibles para Redis.',
        'Una app que ejecuta PostgreSQL, pgvector o Redis tiene un botón Pasar a Bases de datos: copia los datos a una nueva base gestionada. La app solo se lee, y se queda hasta que la elimines.',
        'Migraciones: elige el proyecto en cada importación, copia también bases pgvector y Redis, e introduce la clave API de Dokploy una sola vez. La clave queda en la memoria de la pestaña hasta que la recargues o cierres sesión.',
      ],
    },
  },
  {
    version: '0.58.0',
    date: '2026-12-24',
    changes: {
      en: [
        'The new Migrations page lists the services of a Dokploy on the same server and imports them one at a time, stopped. Owners and admins find it under System; the Dokploy API key is never stored.',
        'Copy a PostgreSQL database from Dokploy straight into Databases. Dokploy’s own is only read and keeps running. Data written after the copy starts is not included, so stop the apps that use it before the final copy.',
        'An app Dokyr cannot accept no longer stops the whole Dokploy import. It is left out with the reason, and so are Compose stacks.',
      ],
      fr: [
        'La nouvelle page Migrations liste les services d’un Dokploy installé sur le même serveur et les importe un par un, à l’arrêt. Le propriétaire et les administrateurs la trouvent sous Système ; la clé API de Dokploy n’est jamais enregistrée.',
        'Copiez une base PostgreSQL de Dokploy directement dans Bases de données. Celle de Dokploy est seulement lue et continue de tourner. Les données écrites après le début de la copie n’y figurent pas : arrêtez les applications qui l’utilisent avant la copie finale.',
        'Une application que Dokyr ne peut pas accepter n’arrête plus tout l’import depuis Dokploy. Elle est laissée de côté avec la raison, comme les stacks Compose.',
      ],
      ar: [
        'تعرض صفحة الترحيل الجديدة خدمات Dokploy المثبّت على الخادم نفسه وتستوردها واحدة تلو الأخرى وهي متوقفة. يجدها المالك والمسؤولون ضمن قسم النظام، ولا يُحفظ مفتاح API الخاص بـ Dokploy أبدًا.',
        'انسخ قاعدة بيانات PostgreSQL من Dokploy مباشرة إلى قواعد البيانات. تُقرأ قاعدة Dokploy فقط وتستمر في العمل. لا تشمل النسخة ما يُكتب بعد بدء النسخ، لذا أوقف التطبيقات التي تستخدمها قبل النسخة النهائية.',
        'لم يعد تطبيق لا يستطيع Dokyr قبوله يوقف الاستيراد من Dokploy بأكمله، بل يُستبعد مع ذكر السبب، وكذلك حزم Compose.',
      ],
      es: [
        'La nueva página Migraciones lista los servicios de un Dokploy en el mismo servidor y los importa uno por uno, detenidos. El propietario y los administradores la encuentran en Sistema; la clave API de Dokploy nunca se guarda.',
        'Copia una base PostgreSQL de Dokploy directamente en Bases de datos. La de Dokploy solo se lee y sigue funcionando. Lo que se escriba tras empezar la copia no se incluye, así que detén las apps que la usan antes de la copia final.',
        'Una app que Dokyr no puede aceptar ya no detiene toda la importación desde Dokploy. Se deja fuera con el motivo, igual que los stacks de Compose.',
      ],
    },
  },
  {
    version: '0.57.0',
    date: '2026-12-22',
    changes: {
      en: [
        'Move from Dokploy on the same server through the API: import projects, apps, databases and domains, and keep using the existing volumes. The migration guide in the docs covers the switch and the way back.',
        'The panel now starts when Docker Swarm is unavailable. Settings → Servers shows the reason, and containers, the proxy and public database ports reconnect by themselves once Swarm is back.',
        'A hostname used twice no longer blocks routing changes for the other apps. For apps with volumes, the previous container starts again only once the new one has stopped.',
      ],
      fr: [
        'Quittez Dokploy sur le même serveur grâce à l’API : importez projets, applications, bases de données et domaines, en gardant les volumes existants. Le guide de migration de la documentation décrit la bascule et le retour en arrière.',
        'Le panneau démarre désormais même si Docker Swarm est indisponible. Paramètres → Serveurs en affiche la raison, et les conteneurs, le proxy et les ports publics des bases se reconnectent d’eux-mêmes au retour de Swarm.',
        'Un nom d’hôte utilisé deux fois ne bloque plus les changements de routage des autres applications. Pour les applications avec volumes, l’ancien conteneur ne redémarre qu’une fois le nouveau arrêté.',
      ],
      ar: [
        'انتقل من Dokploy على الخادم نفسه عبر واجهة API: استورد المشاريع والتطبيقات وقواعد البيانات والنطاقات مع الاحتفاظ بوحدات التخزين الحالية. يشرح دليل الترحيل في الوثائق خطوات التحويل والرجوع عنه.',
        'تعمل لوحة التحكم الآن حتى عندما لا يكون Docker Swarm متاحًا. يظهر السبب في الإعدادات → الخوادم، وتعود الحاويات والوكيل والمنافذ العامة لقواعد البيانات إلى الاتصال تلقائيًا عند عودة Swarm.',
        'لم يعد اسم المضيف المستخدم مرتين يمنع تغييرات التوجيه للتطبيقات الأخرى. وفي التطبيقات ذات وحدات التخزين، لا تعمل الحاوية السابقة من جديد إلا بعد توقف الحاوية الجديدة.',
      ],
      es: [
        'Pasa de Dokploy a Dokyr en el mismo servidor mediante la API: importa proyectos, aplicaciones, bases de datos y dominios, y sigue usando los volúmenes existentes. La guía de migración de la documentación explica el cambio y la vuelta atrás.',
        'El panel ahora arranca aunque Docker Swarm no esté disponible. Ajustes → Servidores muestra el motivo, y los contenedores, el proxy y los puertos públicos de las bases de datos se reconectan solos cuando Swarm vuelve.',
        'Un nombre de host usado dos veces ya no bloquea los cambios de enrutamiento de las demás aplicaciones. En las aplicaciones con volúmenes, el contenedor anterior solo vuelve a arrancar cuando el nuevo se ha detenido.',
      ],
    },
  },
  {
    version: '0.56.0',
    date: '2026-12-20',
    changes: {
      en: [
        'Create and manage Hermes agents in AI Agents. Choose a model, connect messaging channels, and check logs or open a terminal from the panel.',
        'Track token usage and estimated costs for each agent, set spending limits, and complete OAuth sign-ins from your browser.',
      ],
      fr: [
        'Créez et gérez vos agents Hermes dans AI Agents. Choisissez un modèle, connectez vos messageries et consultez les journaux ou ouvrez un terminal depuis le panneau.',
        'Suivez la consommation de jetons et les coûts estimés de chaque agent, fixez des plafonds de dépenses et terminez les connexions OAuth dans votre navigateur.',
      ],
      ar: [
        'أنشئ وكلاء Hermes وأدرهم من قسم AI Agents. اختر نموذجًا واربط قنوات المراسلة وراجع السجلات أو افتح الطرفية من لوحة التحكم.',
        'تابع استهلاك الرموز والتكاليف التقديرية لكل وكيل، وحدّد سقف الإنفاق وأكمل تسجيل الدخول عبر OAuth من متصفحك.',
      ],
      es: [
        'Crea y gestiona agentes Hermes en AI Agents. Elige un modelo, conecta canales de mensajería y consulta los registros o abre una terminal desde el panel.',
        'Revisa el consumo de tokens y los costes estimados de cada agente, fija límites de gasto y completa el inicio de sesión con OAuth desde el navegador.',
      ],
    },
  },
  {
    version: '0.55.0',
    date: '2026-12-20',
    changes: {
      en: [
        'Change an existing app’s VPC in Settings → VPC. The switch takes effect on the next successful deployment. You can cancel it before deploying.',
        'Stop a database to change its VPC in Settings, then start it again. Server owners can also switch a manager database to a single Swarm replica pinned to its original volume.',
      ],
      fr: [
        'Modifiez le VPC d’une application dans Paramètres → VPC. Le changement prendra effet au prochain déploiement réussi. Vous pouvez l’annuler avant de déployer.',
        'Arrêtez la base pour changer son VPC dans les paramètres, puis redémarrez-la. Le propriétaire du serveur peut aussi passer une base du gestionnaire sur Swarm avec une seule réplique sur son volume d’origine.',
      ],
      ar: [
        'غيّر شبكة VPC لتطبيق موجود من الإعدادات. يسري التغيير عند نجاح النشر التالي، ويمكنك إلغاؤه قبل النشر.',
        'أوقف قاعدة البيانات لتغيير شبكة VPC من الإعدادات ثم شغّلها مجددًا. يمكن لمالك الخادم أيضًا تشغيل قاعدة بيانات المدير على Swarm بنسخة واحدة تستخدم وحدة التخزين الأصلية.',
      ],
      es: [
        'Cambia la VPC de una aplicación en Ajustes → VPC. El cambio se aplica en el próximo despliegue correcto. Puedes cancelarlo antes de desplegar.',
        'Detén la base de datos para cambiar su VPC en los ajustes y vuelve a iniciarla. El propietario del servidor también puede pasar una base del gestor a Swarm con una sola réplica en su volumen original.',
      ],
    },
  },
  {
    version: '0.54.0',
    date: '2026-12-20',
    changes: {
      en: [
        'Choose a VPC when creating an app or database. Services on the same VPC can connect privately across projects. Leave the box unchecked to isolate a workload.',
        'Existing connections stay in place. Built-in storage, registry, mail and DNS services remain available across networks.',
      ],
      fr: [
        'Choisissez un VPC à la création d’une application ou d’une base de données. Les services du même VPC communiquent en privé entre projets. Laissez la case décochée pour isoler un service.',
        'Les connexions existantes sont conservées. Le stockage, le registre, la messagerie et le DNS intégrés restent accessibles sur tous les réseaux.',
      ],
      ar: [
        'اختر شبكة VPC عند إنشاء تطبيق أو قاعدة بيانات. تتصل الخدمات على الشبكة نفسها بشكل خاص عبر المشاريع. اترك الخيار دون تحديد لعزل الخدمة.',
        'تبقى الاتصالات الحالية كما هي. تظل خدمات التخزين والسجل والبريد وDNS المدمجة متاحة عبر الشبكات.',
      ],
      es: [
        'Elige una VPC al crear una aplicación o base de datos. Los servicios de la misma VPC pueden conectarse de forma privada entre proyectos. Deja la casilla sin marcar para aislar un servicio.',
        'Se mantienen las conexiones existentes. El almacenamiento, el registro, el correo y el DNS integrados siguen disponibles en todas las redes.',
      ],
    },
  },
  {
    version: '0.53.0',
    date: '2026-12-20',
    changes: {
      en: [
        'New projects get a private Docker network (VPC) by default on standalone Docker and Swarm. Platform admins can choose a shared network instead.',
        'Projects with apps or databases keep their current network. Server owners can check and migrate them in Project → Settings, with time to test before disconnecting the old network.',
      ],
      fr: [
        'Les nouveaux projets utilisent par défaut un réseau Docker privé (VPC) sur Docker autonome et Swarm. Les administrateurs de la plateforme peuvent choisir un réseau partagé.',
        'Les projets avec des applications ou des bases de données conservent leur réseau. Le propriétaire du serveur peut lancer la migration dans les paramètres du projet et tester le nouveau réseau avant de déconnecter l’ancien.',
      ],
      ar: [
        'تستخدم المشاريع الجديدة شبكة Docker خاصة (VPC) افتراضيًا على Docker المستقل وSwarm. يمكن لمسؤولي المنصة اختيار شبكة مشتركة.',
        'تحتفظ المشاريع التي تضم تطبيقات أو قواعد بيانات بشبكتها الحالية. يمكن لمالك الخادم بدء الترحيل من إعدادات المشروع واختبار الشبكة الجديدة قبل فصل القديمة.',
      ],
      es: [
        'Los proyectos nuevos usan una red privada de Docker (VPC) por defecto en Docker independiente y Swarm. Los administradores de la plataforma pueden elegir una red compartida.',
        'Los proyectos con aplicaciones o bases de datos conservan su red actual. El propietario del servidor puede iniciar la migración en los ajustes del proyecto y probar la nueva red antes de desconectar la anterior.',
      ],
    },
  },
  {
    version: '0.52.0',
    date: '2026-12-20',
    changes: {
      en: [
        'When enabling Swarm, you can now set up a private WireGuard network in Settings → Servers. Updating alone leaves your network unchanged.',
        'Add worker guides you through generating a key on the worker, authorizing its public key and joining Swarm over the tunnel.',
      ],
      fr: [
        'Lors de l’activation de Swarm, vous pouvez créer un réseau privé WireGuard dans les paramètres des serveurs. La mise à jour seule ne modifie pas votre réseau.',
        'Un guide vous aide à générer une clé sur le worker, à autoriser sa clé publique et à rejoindre Swarm via le tunnel.',
      ],
      ar: [
        'عند تفعيل Swarm، يمكنك إعداد شبكة WireGuard خاصة من إعدادات الخوادم. لن يغيّر التحديث وحده شبكتك.',
        'يرشدك معالج إضافة عامل إلى إنشاء مفتاح على العامل واعتماد مفتاحه العام والانضمام إلى Swarm عبر النفق.',
      ],
      es: [
        'Al activar Swarm, puedes configurar una red privada WireGuard en los ajustes de servidores. La actualización por sí sola no modifica tu red.',
        'Una guía te ayuda a generar una clave en el nodo, autorizar su clave pública y unirte a Swarm a través del túnel.',
      ],
    },
  },
  {
    version: '0.51.0',
    date: '2026-12-19',
    changes: {
      en: [
        'Manage multiple servers in Settings → Servers. Updating keeps existing standalone apps and databases on their current host. Enabling Swarm is optional.',
        'Choose separate servers for an app and its database, including WordPress and MariaDB. See where each app runs and keep local volumes pinned to their server.',
      ],
      fr: [
        'Gérez plusieurs serveurs dans les paramètres. Les applications autonomes et les bases existantes restent sur leur serveur après la mise à jour. Swarm reste facultatif.',
        'Choisissez des serveurs distincts pour une application et sa base, y compris WordPress et MariaDB. Les volumes locaux restent attachés à leur serveur.',
      ],
      ar: [
        'يمكنك إدارة عدة خوادم من الإعدادات. تبقى التطبيقات المستقلة وقواعد البيانات الحالية على خوادمها عند التحديث. تفعيل Swarm اختياري.',
        'اختر خادمين مختلفين للتطبيق وقاعدة بياناته، بما في ذلك WordPress وMariaDB. تبقى وحدات التخزين المحلية مرتبطة بخادمها.',
      ],
      es: [
        'Administra varios servidores desde los ajustes. Al actualizar, las aplicaciones independientes y las bases de datos existentes permanecen en su servidor. Activar Swarm es opcional.',
        'Elige servidores distintos para una aplicación y su base de datos, incluidos WordPress y MariaDB. Los volúmenes locales permanecen en su servidor.',
      ],
    },
  },
  {
    version: '0.50.0',
    date: '2026-12-18',
    changes: {
      en: [
        'Fresh installations can run stateless apps with multiple replicas on a single Docker Swarm server. Existing installations keep standalone Docker.',
        'Dokyr checks each replica before switching traffic. If deployment fails, the previous version keeps serving requests.',
      ],
      fr: [
        'Les nouvelles installations peuvent exécuter plusieurs réplicas des applications sans état sur un seul serveur Docker Swarm. Les installations existantes conservent Docker en mode autonome.',
        'Dokyr vérifie chaque réplica avant de basculer le trafic. Si le déploiement échoue, la version précédente continue de servir les requêtes.',
      ],
      ar: [
        'يمكن للتثبيتات الجديدة تشغيل عدة نسخ من التطبيقات عديمة الحالة على خادم Docker Swarm واحد. تستمر التثبيتات الحالية في استخدام Docker المستقل.',
        'يتحقق Dokyr من كل نسخة قبل تحويل حركة المرور. إذا فشل النشر، يستمر الإصدار السابق في خدمة الطلبات.',
      ],
      es: [
        'Las instalaciones nuevas pueden ejecutar varias réplicas de aplicaciones sin estado en un solo servidor Docker Swarm. Las instalaciones existentes mantienen Docker en modo independiente.',
        'Dokyr comprueba cada réplica antes de redirigir el tráfico. Si falla el despliegue, la versión anterior sigue atendiendo solicitudes.',
      ],
    },
  },
  {
    version: '0.49.0',
    date: '2026-12-15',
    changes: {
      en: [
        'Configure one or two shared nameservers under Domains → PowerDNS for new zones. Existing zones keep their records.',
        'Choose DNS hosting when adding a domain. Open DNS records directly from the domain list for hosted zones.',
      ],
      fr: [
        'Configurez un ou deux serveurs de noms partagés dans Domaines → PowerDNS pour les nouvelles zones. Les zones existantes conservent leurs enregistrements.',
        'Choisissez l’hébergement DNS lors de l’ajout d’un domaine et accédez aux enregistrements des zones hébergées depuis la liste des domaines.',
      ],
      ar: [
        'اضبط خادم أسماء مشتركًا أو اثنين للمناطق الجديدة في قسم PowerDNS ضمن النطاقات. تحتفظ المناطق الحالية بسجلاتها.',
        'اختر استضافة DNS عند إضافة نطاق وافتح سجلات المناطق المستضافة مباشرة من قائمة النطاقات.',
      ],
      es: [
        'Configura uno o dos servidores de nombres compartidos en Dominios → PowerDNS para las zonas nuevas. Las zonas existentes conservan sus registros.',
        'Elige si quieres alojar el DNS al añadir un dominio y abre los registros de las zonas alojadas desde la lista de dominios.',
      ],
    },
  },
  {
    version: '0.48.0',
    date: '2026-12-15',
    changes: {
      en: [
        'Add a domain directly from Domains and optionally set up its PowerDNS zone.',
        'Preview nameservers and copy their names and IP addresses for your registrar.',
      ],
      fr: [
        'Ajoutez un domaine depuis la page Domaines et créez sa zone PowerDNS si vous le souhaitez.',
        'Prévisualisez les serveurs de noms et copiez leurs noms et adresses IP pour votre bureau d’enregistrement.',
      ],
      ar: [
        'أضف نطاقًا من صفحة النطاقات مع إمكانية إنشاء منطقة PowerDNS له.',
        'عاين خوادم الأسماء وانسخ أسماءها وعناوين IP لإدخالها لدى مسجّل النطاق.',
      ],
      es: [
        'Añade un dominio desde Dominios y configura su zona de PowerDNS si lo deseas.',
        'Consulta los servidores de nombres y copia sus nombres y direcciones IP para tu registrador.',
      ],
    },
  },
  {
    version: '0.47.0',
    date: '2026-12-15',
    changes: {
      en: [
        'See each host, its destination and DNS status in one row. Expand it to manage routes and check IP addresses.',
        'Search by hostname, app or path, filter apps and services, or jump straight to DNS records and redirects in their own tabs.',
      ],
      fr: [
        'Chaque ligne affiche un hôte, sa destination et son état DNS. Dépliez-la pour gérer les routes et consulter les adresses IP.',
        'Recherchez un hôte, une application ou un chemin, filtrez les applications et services, ou ouvrez les onglets des enregistrements DNS et des redirections.',
      ],
      ar: [
        'يعرض كل صف اسم المضيف ووجهته وحالة DNS. وسّع الصف لإدارة المسارات والتحقق من عناوين IP.',
        'ابحث باسم المضيف أو التطبيق أو المسار، وصفِّ النتائج حسب التطبيقات والخدمات، أو انتقل إلى علامتَي تبويب سجلات DNS وإعادة التوجيه.',
      ],
      es: [
        'Cada fila muestra un host, su destino y el estado del DNS. Despliégala para gestionar rutas y consultar las direcciones IP.',
        'Busca por host, aplicación o ruta, filtra por aplicaciones y servicios o abre las pestañas de registros DNS y redirecciones.',
      ],
    },
  },
  {
    version: '0.46.0',
    date: '2026-12-15',
    changes: {
      en: [
        'The Domains page groups subdomains under their main domain. Open it to see subdomains, routes and DNS records.',
        'Follow PowerDNS setup in a notification on any page. Open the provisioning log or view the latest 200 container log lines.',
        'PowerDNS uses the server’s public addresses when detected so it can share port 53 with a local resolver.',
      ],
      fr: [
        'La page Domaines regroupe les sous-domaines par domaine principal. Ouvrez un domaine pour voir ses sous-domaines, ses routes et ses enregistrements DNS.',
        'Suivez la configuration de PowerDNS depuis une notification sur chaque page. Consultez le journal de configuration ou les 200 dernières lignes du journal du conteneur.',
        'PowerDNS utilise les adresses publiques détectées sur le serveur pour partager le port 53 avec le résolveur local.',
      ],
      ar: [
        'تجمع صفحة النطاقات النطاقات الفرعية تحت نطاقها الرئيسي. افتح النطاق لعرض نطاقاته الفرعية ومساراته وسجلات DNS.',
        'تابع إعداد PowerDNS من إشعار يظهر في أي صفحة، وافتح سجل الإعداد أو اعرض آخر 200 سطر من سجل الحاوية.',
        'يستخدم PowerDNS عناوين الخادم العامة عند اكتشافها ليتمكن من مشاركة المنفذ 53 مع محلل DNS المحلي.',
      ],
      es: [
        'La página Dominios agrupa los subdominios bajo su dominio principal. Abre un dominio para ver sus subdominios, rutas y registros DNS.',
        'Sigue la configuración de PowerDNS desde una notificación en cualquier página. Consulta el registro de configuración o las últimas 200 líneas del registro del contenedor.',
        'PowerDNS usa las direcciones públicas detectadas en el servidor para compartir el puerto 53 con el resolvedor local.',
      ],
    },
  },
  {
    version: '0.45.0',
    date: '2026-12-15',
    changes: {
      en: [
        'Group routes by domain and manage DNS records in the panel with optional PowerDNS hosting.',
        'Sync mail records to PowerDNS. Automatic publication waits for both DKIM keys and skips conflicting batches.',
        'Follow mail server setup and shutdown in the background and open the log to see each step.',
      ],
      fr: [
        'Retrouvez les routes par domaine et gérez les enregistrements DNS dans le panneau avec l’hébergement PowerDNS facultatif.',
        'Synchronisez les enregistrements de messagerie avec PowerDNS. La publication automatique attend les deux clés DKIM et ignore les lots en conflit.',
        'Suivez la configuration et l’arrêt du serveur de messagerie en arrière-plan et consultez chaque étape dans le journal.',
      ],
      ar: [
        'تصفّح المسارات حسب النطاق وأدِر سجلات DNS من اللوحة عبر استضافة PowerDNS الاختيارية.',
        'زامن سجلات البريد مع PowerDNS. ينتظر النشر التلقائي توفر مفتاحَي DKIM ويتخطى المجموعة كاملة عند وجود تعارض.',
        'تابع إعداد خادم البريد وإيقافه في الخلفية وافتح السجل للاطلاع على كل خطوة.',
      ],
      es: [
        'Consulta las rutas por dominio y gestiona los registros DNS desde el panel con el alojamiento opcional de PowerDNS.',
        'Sincroniza los registros de correo con PowerDNS. La publicación automática espera a que estén disponibles ambas claves DKIM y omite los lotes con conflictos.',
        'Sigue la configuración y el apagado del servidor de correo en segundo plano y consulta cada paso en el registro.',
      ],
    },
  },
  {
    version: '0.44.0',
    date: '2026-12-10',
    changes: {
      en: [
        'Teams: host many customers on one server, each team with its own projects, members and limits, managed from Settings.',
        'Move apps from CapRover: import apps with their ports, aliases and images, then cut over when ready.',
        'Mail server: domains proved by their MX record, mailboxes, forwards and catch-all, webmail, and SMTP for your apps.',
        'Outgoing mail can go through a relay, waits in a Queue tab, respects a per-domain hourly limit, and forwarded mail is sent as the forwarding address.',
      ],
      fr: [
        'Équipes : hébergez plusieurs clients sur un même serveur, chaque équipe avec ses projets, ses membres et ses limites, gérées depuis les Paramètres.',
        'Migration depuis CapRover : importez vos applications avec leurs ports, alias et images, puis basculez quand vous êtes prêt.',
        'Serveur mail : domaines vérifiés par leur enregistrement MX, boîtes aux lettres, transferts et catch-all, webmail, et SMTP pour vos applications.',
        'Le courrier sortant peut passer par un relais, attend dans un onglet File d’attente, respecte une limite horaire par domaine, et les transferts partent sous l’adresse de transfert.',
      ],
      ar: [
        'الفرق: استضف عدة عملاء على خادم واحد، لكل فريق مشاريعه وأعضاؤه وحدوده، وتُدار من الإعدادات.',
        'الانتقال من CapRover: استورد التطبيقات مع منافذها وأسمائها البديلة وصورها، ثم انتقل عندما تكون جاهزًا.',
        'خادم البريد: نطاقات يُتحقق منها عبر سجل MX، وصناديق بريد، وتحويلات وعنوان شامل، وبريد ويب، وSMTP لتطبيقاتك.',
        'يمكن إرسال البريد الصادر عبر مُرحِّل، وينتظر في تبويب قائمة الانتظار، ويلتزم بحد إرسال لكل ساعة لكل نطاق، ويُرسل البريد المحوَّل باسم عنوان التحويل.',
      ],
      es: [
        'Equipos: aloja muchos clientes en un mismo servidor, cada equipo con sus proyectos, miembros y límites, gestionados desde Ajustes.',
        'Migra desde CapRover: importa apps con sus puertos, alias e imágenes, y haz el cambio cuando estés listo.',
        'Servidor de correo: dominios verificados por su registro MX, buzones, reenvíos y catch-all, webmail y SMTP para tus apps.',
        'El correo saliente puede pasar por un relé, espera en una pestaña Cola, respeta un límite por hora por dominio, y el correo reenviado sale con la dirección de reenvío.',
      ],
    },
  },
  {
    version: '0.43.0',
    date: '2026-12-08',
    changes: {
      en: [
        'AI agents (MCP) at /mcp: connect Claude, ChatGPT, VS Code or Cursor to inspect logs, deploy apps, and manage projects, databases and routes under your role.',
        'OAuth 2.1 sign-in with PKCE on HTTPS panels: approve read-only or full role access in your browser, and disconnect clients under API tokens.',
        'Every agent action appears in Activity under your account, and browser-only endpoints (users, backups, host terminal) stay off limits.',
      ],
      fr: [
        'Agents IA (MCP) sur /mcp : connectez Claude, ChatGPT, VS Code ou Cursor pour lire les journaux, déployer et gérer projets, bases et routes avec votre rôle.',
        'Connexion OAuth 2.1 avec PKCE sur les panneaux HTTPS : approuvez un accès en lecture seule ou complet dans votre navigateur, et déconnectez une application depuis Jetons API.',
        'Chaque action d’agent apparaît dans l’Activité sous votre compte, et les écrans réservés au navigateur (utilisateurs, sauvegardes, terminal hôte) restent protégés.',
      ],
      ar: [
        'وكلاء الذكاء الاصطناعي (MCP) على /mcp: اربط Claude أو ChatGPT أو VS Code أو Cursor لقراءة السجلات ونشر التطبيقات وإدارة المشاريع وقواعد البيانات والمسارات بصلاحيات دورك.',
        'تسجيل دخول OAuth 2.1 مع PKCE على اللوحات التي تعمل عبر HTTPS: وافق على القراءة فقط أو كامل صلاحيات دورك من المتصفح، وافصل التطبيقات من رموز API.',
        'تظهر كل عملية يقوم بها الوكيل في النشاط تحت حسابك، وتبقى الصفحات الحساسة (المستخدمون، النسخ الاحتياطية، طرفية الخادم) للمتصفح فقط.',
      ],
      es: [
        'Agentes de IA (MCP) en /mcp: conecta Claude, ChatGPT, VS Code o Cursor para ver registros, desplegar apps y gestionar proyectos, bases de datos y rutas con tu rol.',
        'Inicio de sesión OAuth 2.1 con PKCE en paneles HTTPS: aprueba acceso de solo lectura o completo en el navegador, y desconecta aplicaciones desde Tokens API.',
        'Cada acción del agente aparece en Actividad bajo tu cuenta, y las funciones exclusivas del navegador (usuarios, copias de seguridad, terminal del host) siguen protegidas.',
      ],
    },
  },
  {
    version: '0.42.0',
    date: '2026-11-26',
    changes: {
      en: [
        'Redirects on the Routing page: send www.example.com to example.com, or an old name to a new one, with the path kept.',
        'Volume backups in an app\'s Settings → Volumes: copy a named volume to S3 storage, restore it, delete it. On demand for now, not on a schedule.',
        'Invites can be sent by email, through the mail server of an email notification channel.',
        'The owner can hand the panel over to another member, after confirming their password.',
      ],
      fr: [
        'Redirections sur la page Routage : envoyez www.example.com vers example.com, ou un ancien nom vers un nouveau, chemin conservé.',
        'Sauvegardes de volumes dans Paramètres → Volumes d’une app : copiez un volume nommé vers un stockage S3, restaurez-le, supprimez-le. À la demande pour l’instant, sans planification.',
        'Les invitations peuvent être envoyées par e-mail, via le serveur de messagerie d’un canal de notification par e-mail.',
        'Le propriétaire peut céder le panneau à un autre membre, après confirmation de son mot de passe.',
      ],
      ar: [
        'إعادات التوجيه في صفحة التوجيه: أرسل www.example.com إلى example.com، أو اسمًا قديمًا إلى اسم جديد، مع الإبقاء على المسار.',
        'نسخ وحدات التخزين في الإعدادات ← وحدات التخزين للتطبيق: انسخ وحدة تخزين مسمّاة إلى تخزين S3، استعدها، احذفها. عند الطلب حاليًا، بلا جدولة.',
        'يمكن إرسال الدعوات بالبريد الإلكتروني عبر خادم بريد قناة إشعارات بالبريد.',
        'يستطيع المالك تسليم اللوحة إلى عضو آخر بعد تأكيد كلمة مروره.',
      ],
      es: [
        'Redirecciones en la página Enrutamiento: envía www.example.com a example.com, o un nombre antiguo a uno nuevo, con la ruta conservada.',
        'Copias de volúmenes en Ajustes → Volúmenes de una app: copia un volumen con nombre a un almacenamiento S3, restáuralo, elimínalo. Bajo demanda por ahora, sin programación.',
        'Las invitaciones pueden enviarse por correo, mediante el servidor de correo de un canal de notificación por correo.',
        'El propietario puede ceder el panel a otro miembro, tras confirmar su contraseña.',
      ],
    },
  },
  {
    version: '0.41.0',
    date: '2026-11-26',
    changes: {
      en: [
        'The Backup page lists the containers the panel no longer knows, which a restore of an older backup can leave running, and lets an admin remove them. Their volumes stay.',
        'Restoring the panel no longer removes an old backup: the copy taken before the restore is not counted against the number kept.',
      ],
      fr: [
        'La page Sauvegarde liste les conteneurs que le panneau ne connaît plus, qu’une restauration d’une sauvegarde ancienne peut laisser tourner, et permet à un administrateur de les supprimer. Leurs volumes restent.',
        'Restaurer le panneau ne supprime plus d’ancienne sauvegarde : la copie faite avant la restauration ne compte pas dans le nombre conservé.',
      ],
      ar: [
        'صفحة النسخ الاحتياطي تسرد الحاويات التي لم تعد اللوحة تعرفها، والتي قد تتركها استعادة نسخة قديمة قيد التشغيل، وتتيح للمسؤول حذفها. تبقى وحدات تخزينها.',
        'استعادة اللوحة لم تعد تحذف نسخة قديمة: النسخة المأخوذة قبل الاستعادة لا تُحتسب ضمن العدد المحتفظ به.',
      ],
      es: [
        'La página Copia de seguridad lista los contenedores que el panel ya no conoce, que restaurar una copia antigua puede dejar en marcha, y permite a un administrador eliminarlos. Sus volúmenes se conservan.',
        'Restaurar el panel ya no elimina una copia antigua: la copia hecha antes de restaurar no cuenta para el número conservado.',
      ],
    },
  },
  {
    version: '0.40.1',
    date: '2026-11-25',
    changes: {
      en: [
        'Restoring the panel now asks in a confirmation dialog, which says what is lost and what stays safe.',
        'Settings → Builds warns when more builds run at once than the CPU cap has cores: they share the cap, so each build gets slower.',
        'Attempts at a backup\'s passphrase are limited, like sign-in attempts.',
      ],
      fr: [
        'La restauration du panneau demande maintenant confirmation dans une boîte de dialogue, qui indique ce qui est perdu et ce qui reste à l’abri.',
        'Paramètres → Builds avertit quand plus de builds tournent en même temps que le plafond CPU n’a de cœurs : ils se partagent le plafond, chaque build ralentit.',
        'Les essais de phrase secrète d’une sauvegarde sont limités, comme les tentatives de connexion.',
      ],
      ar: [
        'استعادة اللوحة تطلب الآن التأكيد في مربع حوار يوضح ما سيُفقد وما يبقى آمنًا.',
        'الإعدادات ← عمليات البناء تحذّر عندما يتجاوز عدد عمليات البناء المتزامنة عدد أنوية حد المعالج: تتقاسم الحد فيصبح كل بناء أبطأ.',
        'محاولات إدخال عبارة مرور النسخة الاحتياطية محدودة، مثل محاولات تسجيل الدخول.',
      ],
      es: [
        'Restaurar el panel ahora pide confirmación en un diálogo que dice qué se pierde y qué queda a salvo.',
        'Ajustes → Builds avisa cuando hay más builds a la vez que núcleos en el límite de CPU: comparten el límite y cada build va más lento.',
        'Los intentos de frase de contraseña de una copia están limitados, como los de inicio de sesión.',
      ],
    },
  },
  {
    version: '0.40.0',
    date: '2026-11-25',
    changes: {
      en: [
        'Restore the panel from Settings → Backup: the owner picks a backup, enters its passphrase and confirms. The panel backs up its current state first, then restarts on the chosen backup.',
        'Settings → Builds sets how many builds run at once. The default is now two.',
      ],
      fr: [
        'Restaurez le panneau depuis Paramètres → Sauvegarde : le propriétaire choisit une sauvegarde, saisit sa phrase secrète et confirme. Le panneau sauvegarde d’abord son état actuel, puis redémarre sur la sauvegarde choisie.',
        'Paramètres → Builds règle le nombre de builds exécutés en même temps. La valeur par défaut est maintenant deux.',
      ],
      ar: [
        'استعد اللوحة من الإعدادات ← النسخ الاحتياطي: يختار المالك نسخة، يُدخل عبارة المرور الخاصة بها ثم يؤكد. تحفظ اللوحة حالتها الحالية أولًا، ثم تعيد التشغيل على النسخة المختارة.',
        'الإعدادات ← عمليات البناء تحدد عدد عمليات البناء التي تعمل في الوقت نفسه. القيمة الافتراضية الآن اثنتان.',
      ],
      es: [
        'Restaura el panel desde Ajustes → Copia de seguridad: el propietario elige una copia, escribe su frase de contraseña y confirma. El panel guarda primero su estado actual y luego se reinicia con la copia elegida.',
        'Ajustes → Builds define cuántos builds se ejecutan a la vez. El valor predeterminado ahora es dos.',
      ],
    },
  },
  {
    version: '0.39.0',
    date: '2026-11-24',
    changes: {
      en: [
        'Act on several apps at once: tick apps in a project\'s list, and a bar at the bottom deploys, restarts, stops, starts or deletes them together.',
        'Each of these asks before it runs and names the apps. Deleting several apps asks for your password, or a passkey if you have one.',
      ],
      fr: [
        'Agissez sur plusieurs applications à la fois : cochez-les dans la liste d’un projet, et une barre en bas les déploie, redémarre, arrête, démarre ou supprime ensemble.',
        'Chaque action demande confirmation et nomme les applications. Supprimer plusieurs applications demande votre mot de passe, ou une clé d’accès si vous en avez une.',
      ],
      ar: [
        'نفّذ إجراءً على عدة تطبيقات دفعة واحدة: حدّدها في قائمة المشروع، فيظهر شريط في الأسفل لنشرها أو إعادة تشغيلها أو إيقافها أو تشغيلها أو حذفها معًا.',
        'كل إجراء يطلب التأكيد ويذكر أسماء التطبيقات. حذف عدة تطبيقات يطلب كلمة المرور، أو مفتاح مرور إن كان لديك واحد.',
      ],
      es: [
        'Actúa sobre varias apps a la vez: márcalas en la lista de un proyecto y una barra inferior las despliega, reinicia, detiene, inicia o elimina juntas.',
        'Cada acción pide confirmación y nombra las apps. Eliminar varias apps pide tu contraseña, o una passkey si tienes una.',
      ],
    },
  },
  {
    version: '0.38.0',
    date: '2026-11-24',
    changes: {
      en: [
        'New template: SigNoz, for traces, metrics and logs over OpenTelemetry. It creates four apps: SigNoz, its collector, ClickHouse and its keeper. Deploy them in this order: keeper, ClickHouse, collector, then SigNoz.',
        'A template can now create several apps at once. Its card says how many, and the summary lists them before you create.',
      ],
      fr: [
        'Nouveau modèle : SigNoz, pour les traces, métriques et journaux via OpenTelemetry. Il crée quatre applications : SigNoz, son collector, ClickHouse et son keeper. Déployez-les dans cet ordre : keeper, ClickHouse, collector, puis SigNoz.',
        'Un modèle peut maintenant créer plusieurs applications à la fois. Sa carte indique combien, et le résumé les liste avant la création.',
      ],
      ar: [
        'قالب جديد: SigNoz للتتبعات والمقاييس والسجلات عبر OpenTelemetry. ينشئ أربعة تطبيقات: SigNoz و collector و ClickHouse و keeper. انشرها بهذا الترتيب: keeper ثم ClickHouse ثم collector ثم SigNoz.',
        'يمكن للقالب الآن إنشاء عدة تطبيقات دفعة واحدة. بطاقته تذكر عددها، والملخص يسردها قبل الإنشاء.',
      ],
      es: [
        'Nueva plantilla: SigNoz, para trazas, métricas y registros con OpenTelemetry. Crea cuatro apps: SigNoz, su collector, ClickHouse y su keeper. Despliégalas en este orden: keeper, ClickHouse, collector y luego SigNoz.',
        'Una plantilla ahora puede crear varias apps a la vez. Su tarjeta indica cuántas, y el resumen las lista antes de crear.',
      ],
    },
  },
  {
    version: '0.37.1',
    date: '2026-11-22',
    changes: {
      en: [
        'DNS status: a hostname that points at this server now says Verified. A panel installed with Docker could not see the server’s own address, so every hostname stayed Unconfirmed.',
        'New DNS status Cloudflare, for a hostname whose record goes through Cloudflare’s proxy.',
      ],
      fr: [
        'État DNS : un nom d’hôte qui pointe vers ce serveur indique maintenant Vérifié. Un panneau installé avec Docker ne voyait pas l’adresse du serveur, et tous les noms d’hôte restaient Non confirmé.',
        'Nouvel état DNS Cloudflare, pour un nom d’hôte dont l’enregistrement passe par le proxy de Cloudflare.',
      ],
      ar: [
        'حالة DNS: اسم المضيف الذي يشير إلى هذا الخادم يظهر الآن «تم التحقق». اللوحة المثبّتة عبر Docker لم تكن ترى عنوان الخادم نفسه، فبقيت كل الأسماء «غير مؤكد».',
        'حالة DNS جديدة «Cloudflare» لاسم المضيف الذي يمرّ سجله عبر وسيط Cloudflare.',
      ],
      es: [
        'Estado DNS: un nombre de host que apunta a este servidor ahora indica Verificado. Un panel instalado con Docker no veía la dirección del propio servidor, y todos los nombres de host quedaban Sin confirmar.',
        'Nuevo estado DNS Cloudflare, para un nombre de host cuyo registro pasa por el proxy de Cloudflare.',
      ],
    },
  },
  {
    version: '0.37.0',
    date: '2026-11-22',
    changes: {
      en: [
        'Fixed: a hostname that sits under a wildcard route (app.example.com beside *.example.com) got no certificate, so opening it failed with an SSL error. It gets its certificate as soon as the panel is updated.',
        'Routing is one compact list: a line per hostname, a line per path. An app’s Routing tab shows only its own routes, and projects have a Routing tab with the routes of all their apps.',
        'The Routing page has a filter by hostname, path, app or project once the list grows.',
      ],
      fr: [
        'Corrigé : un nom d’hôte placé sous une route générique (app.example.com à côté de *.example.com) n’obtenait pas de certificat, et son ouverture échouait avec une erreur SSL. Il reçoit son certificat dès la mise à jour du panneau.',
        'Le Routage est une seule liste compacte : une ligne par nom d’hôte, une ligne par chemin. L’onglet Routage d’une app ne montre que ses propres routes, et les projets ont un onglet Routage avec les routes de toutes leurs apps.',
        'La page Routage propose un filtre par nom d’hôte, chemin, app ou projet quand la liste s’allonge.',
      ],
      ar: [
        'إصلاح: اسم المضيف الواقع تحت مسار شامل (app.example.com بجانب ‎*.example.com) لم يكن يحصل على شهادة، فكان فتحه يفشل بخطأ SSL. يحصل على شهادته فور تحديث اللوحة.',
        '«التوجيه» قائمة واحدة مضغوطة: سطر لكل اسم مضيف وسطر لكل مسار. تبويب «التوجيه» في التطبيق يعرض مساراته فقط، وللمشاريع تبويب «التوجيه» بمسارات كل تطبيقاتها.',
        'في صفحة «التوجيه» تصفية حسب اسم المضيف أو المسار أو التطبيق أو المشروع عندما تطول القائمة.',
      ],
      es: [
        'Corregido: un nombre de host situado bajo una ruta comodín (app.example.com junto a *.example.com) no obtenía certificado, y abrirlo fallaba con un error de SSL. Recibe su certificado en cuanto se actualiza el panel.',
        'Enrutamiento es una sola lista compacta: una línea por nombre de host, una línea por ruta. La pestaña Enrutamiento de una app muestra solo sus propias rutas, y los proyectos tienen una pestaña Enrutamiento con las rutas de todas sus apps.',
        'La página Enrutamiento tiene un filtro por nombre de host, ruta, app o proyecto cuando la lista crece.',
      ],
    },
  },
  {
    version: '0.36.0',
    date: '2026-11-21',
    changes: {
      en: [
        'Domains become Routing: a route is an address (shop.example.com, or shop.example.com/api) and the app that answers on it. There is no domain to register or attach to a project first: type the hostname and pick the app.',
        'Each app has a Routing tab, the new-app form takes an optional address, and the Routing page in the menu shows every hostname with its DNS status and its paths. The Domains tab of projects is gone.',
        'Your routes are kept by the update. Domains that had no route are not carried over, and *.example.com now has its own HTTPS setting instead of following example.com.',
        'API: /api/routes and /api/hosts replace the /api/domains endpoints; scripts that call the old ones need an update.',
        'The host charts on the overview keep their last ten minutes across a restart or an update.',
      ],
      fr: [
        'Les domaines deviennent le Routage : une route est une adresse (shop.example.com, ou shop.example.com/api) et l’app qui y répond. Plus de domaine à enregistrer ni à rattacher à un projet : saisissez le nom d’hôte et choisissez l’app.',
        'Chaque app a un onglet Routage, le formulaire de nouvelle app accepte une adresse facultative, et la page Routage du menu montre chaque nom d’hôte avec son état DNS et ses chemins. L’onglet Domaines des projets disparaît.',
        'Vos routes sont conservées par la mise à jour. Les domaines sans route ne sont pas repris, et *.example.com a désormais son propre réglage HTTPS au lieu de suivre example.com.',
        'API : /api/routes et /api/hosts remplacent les points d’accès /api/domains ; les scripts qui appellent les anciens doivent être mis à jour.',
        'Les graphiques de l’hôte sur la vue d’ensemble gardent leurs dix dernières minutes après un redémarrage ou une mise à jour.',
      ],
      ar: [
        'النطاقات تصبح «التوجيه»: المسار عنوان (shop.example.com أو shop.example.com/api) والتطبيق الذي يجيب عليه. لم يعد هناك نطاق يُسجَّل أو يُربط بمشروع أولًا: اكتب اسم المضيف واختر التطبيق.',
        'لكل تطبيق تبويب «التوجيه»، ونموذج التطبيق الجديد يقبل عنوانًا اختياريًا، وصفحة «التوجيه» في القائمة تعرض كل اسم مضيف مع حالة DNS ومساراته. أُزيل تبويب النطاقات من المشاريع.',
        'يحتفظ التحديث بمساراتك. النطاقات التي لم يكن لها مسار لا تُنقل، و ‎*.example.com له الآن إعداد HTTPS خاص به بدل أن يتبع example.com.',
        'الواجهة البرمجية: ‎/api/routes و ‎/api/hosts تحلّان محل نقاط ‎/api/domains؛ السكربتات التي تستدعي القديمة تحتاج إلى تحديث.',
        'مخططات الخادم في النظرة العامة تحتفظ بآخر عشر دقائق بعد إعادة التشغيل أو التحديث.',
      ],
      es: [
        'Los dominios pasan a ser Enrutamiento: una ruta es una dirección (shop.example.com, o shop.example.com/api) y la app que responde en ella. Ya no hay un dominio que registrar ni asociar a un proyecto: escribe el nombre de host y elige la app.',
        'Cada app tiene una pestaña Enrutamiento, el formulario de nueva app admite una dirección opcional y la página Enrutamiento del menú muestra cada nombre de host con su estado DNS y sus rutas. La pestaña Dominios de los proyectos desaparece.',
        'La actualización conserva tus rutas. Los dominios sin ruta no se trasladan, y *.example.com tiene ahora su propio ajuste de HTTPS en lugar de seguir a example.com.',
        'API: /api/routes y /api/hosts sustituyen a los endpoints /api/domains; los scripts que llaman a los antiguos necesitan una actualización.',
        'Los gráficos del host en el resumen conservan sus últimos diez minutos tras un reinicio o una actualización.',
      ],
    },
  },
  {
    version: '0.35.0',
    date: '2026-11-20',
    changes: {
      en: [
        'Remote CLI: dokyr apps list, show, create and delete; dokyr deploy follows a deployment’s log live and fails when the deployment does; dokyr deployments shows what is in progress or an app’s history.',
        'Remote CLI: dokyr databases (list, show, create, start, stop, restart, delete) and dokyr registry list for the images of the built-in registry.',
        'These commands need no newer panel than v0.34.0: build the CLI again with make cli to get them.',
        'Maintenance: the OpenTelemetry modules used by the Docker client are updated (a reported weakness that the panel was not exposed to).',
      ],
      fr: [
        'CLI distante : dokyr apps list, show, create et delete ; dokyr deploy suit le journal d’un déploiement en direct et échoue si le déploiement échoue ; dokyr deployments montre ce qui est en cours ou l’historique d’une app.',
        'CLI distante : dokyr databases (list, show, create, start, stop, restart, delete) et dokyr registry list pour les images du registre intégré.',
        'Ces commandes ne demandent pas de panneau plus récent que v0.34.0 : recompilez la CLI avec make cli pour les obtenir.',
        'Maintenance : les modules OpenTelemetry utilisés par le client Docker sont mis à jour (une faiblesse signalée à laquelle le panneau n’était pas exposé).',
      ],
      ar: [
        'واجهة الأوامر عن بُعد: dokyr apps list و show و create و delete؛ و dokyr deploy يتابع سجل النشر مباشرة ويفشل إذا فشل النشر؛ و dokyr deployments يعرض ما يجري الآن أو سجل نشر تطبيق.',
        'واجهة الأوامر عن بُعد: dokyr databases (list, show, create, start, stop, restart, delete) و dokyr registry list لصور السجل المدمج.',
        'لا تحتاج هذه الأوامر إلى لوحة أحدث من v0.34.0: أعد بناء واجهة الأوامر بالأمر make cli للحصول عليها.',
        'صيانة: تحديث وحدات OpenTelemetry التي يستخدمها عميل Docker (ثغرة مُبلَّغ عنها لم تكن اللوحة معرّضة لها).',
      ],
      es: [
        'CLI remota: dokyr apps list, show, create y delete; dokyr deploy sigue el registro de un despliegue en directo y falla si el despliegue falla; dokyr deployments muestra lo que está en curso o el historial de una app.',
        'CLI remota: dokyr databases (list, show, create, start, stop, restart, delete) y dokyr registry list para las imágenes del registro integrado.',
        'Estos comandos no necesitan un panel más nuevo que v0.34.0: vuelve a compilar la CLI con make cli para tenerlos.',
        'Mantenimiento: se actualizan los módulos de OpenTelemetry que usa el cliente de Docker (una debilidad notificada a la que el panel no estaba expuesto).',
      ],
    },
  },
  {
    version: '0.34.0',
    date: '2026-11-20',
    changes: {
      en: [
        'Remote CLI: dokyr status (or whoami) shows which panel you are signed in to, as whom and with which role; dokyr logout revokes the CLI’s token on the panel and forgets it on your machine.',
        'dokyr projects create makes a project from the terminal.',
        'In a terminal the CLI now has colours, framed tables, a spinner while it waits for your approval, and asks for what is missing; in a script it stays plain text. Tab completion: dokyr completion.',
      ],
      fr: [
        'CLI distante : dokyr status (ou whoami) indique sur quel panneau vous êtes connecté, sous quel compte et avec quel rôle ; dokyr logout révoque le jeton de la CLI sur le panneau et l’oublie sur votre machine.',
        'dokyr projects create crée un projet depuis le terminal.',
        'Dans un terminal, la CLI a désormais des couleurs, des tableaux encadrés, un indicateur pendant l’attente de votre approbation, et demande ce qui manque ; dans un script, elle reste en texte brut. Complétion : dokyr completion.',
      ],
      ar: [
        'واجهة الأوامر عن بُعد: dokyr status (أو whoami) يعرض اللوحة التي سجّلت الدخول إليها، وبأي حساب وأي دور؛ و dokyr logout يُبطل رمز واجهة الأوامر في اللوحة وينساه على جهازك.',
        'dokyr projects create ينشئ مشروعًا من الطرفية.',
        'في الطرفية صار لواجهة الأوامر ألوان وجداول مؤطرة ومؤشر انتظار ريثما توافق، وتسأل عمّا ينقص؛ وفي السكربتات تبقى نصًا عاديًا. الإكمال التلقائي: dokyr completion.',
      ],
      es: [
        'CLI remota: dokyr status (o whoami) muestra en qué panel has iniciado sesión, con qué cuenta y con qué rol; dokyr logout revoca el token de la CLI en el panel y lo olvida en tu máquina.',
        'dokyr projects create crea un proyecto desde la terminal.',
        'En una terminal la CLI ahora tiene colores, tablas enmarcadas, un indicador mientras espera tu aprobación, y pregunta lo que falta; en un script sigue siendo texto plano. Autocompletado: dokyr completion.',
      ],
    },
  },
  {
    version: '0.33.0',
    date: '2026-11-20',
    changes: {
      en: [
        'A remote CLI, first step: dokyr login https://your-panel signs in from your own machine through the browser. You approve the device on the panel, and the CLI never sees your password.',
        'The CLI gets an API token named after the device, listed under API tokens and revocable there.',
        'dokyr projects list shows the projects of the panel in the terminal (--json for scripts). No released binaries yet: build it with make cli.',
      ],
      fr: [
        'Une CLI distante, première étape : dokyr login https://votre-panneau vous connecte depuis votre machine en passant par le navigateur. Vous approuvez l’appareil sur le panneau, et la CLI ne voit jamais votre mot de passe.',
        'La CLI reçoit un jeton d’API au nom de l’appareil, listé dans Jetons d’API et révocable à cet endroit.',
        'dokyr projects list affiche les projets du panneau dans le terminal (--json pour les scripts). Pas encore de binaires publiés : compilez-la avec make cli.',
      ],
      ar: [
        'واجهة أوامر عن بُعد، الخطوة الأولى: dokyr login https://your-panel يسجّل دخولك من جهازك عبر المتصفح. توافق على الجهاز في اللوحة، ولا ترى واجهة الأوامر كلمة مرورك أبدًا.',
        'تحصل واجهة الأوامر على رمز API باسم الجهاز، يظهر في صفحة رموز API ويمكن إبطاله منها.',
        'dokyr projects list يعرض مشاريع اللوحة في الطرفية (--json للسكربتات). لا توجد ملفات تنفيذية منشورة بعد: ابنِها بالأمر make cli.',
      ],
      es: [
        'Una CLI remota, primer paso: dokyr login https://tu-panel inicia sesión desde tu propia máquina a través del navegador. Apruebas el dispositivo en el panel, y la CLI nunca ve tu contraseña.',
        'La CLI recibe un token de API con el nombre del dispositivo, que aparece en Tokens de API y se puede revocar allí.',
        'dokyr projects list muestra los proyectos del panel en la terminal (--json para scripts). Aún no hay binarios publicados: compílala con make cli.',
      ],
    },
  },
  {
    version: '0.32.0',
    date: '2026-11-20',
    changes: {
      en: [
        'Security: a maintainer can no longer mount the panel’s own volumes, nor change or open a terminal in an app that mounts a host path (such as the Docker socket); an owner or an admin does.',
        'Apps can no longer forge network traffic on the network they share with the panel, and a hostname the panel used to have is not served by a wildcard route.',
        'An open host shell closes when its user stops being an admin, and resetting the owner password from the server also revokes API tokens.',
        'New guides: first deploy, backups and restore, recovery over SSH, and security.',
      ],
      fr: [
        'Sécurité : un mainteneur ne peut plus monter les volumes du panneau, ni modifier une app qui monte un chemin de l’hôte (comme le socket Docker) ou y ouvrir un terminal ; cela revient au propriétaire ou à un admin.',
        'Les apps ne peuvent plus falsifier le trafic du réseau qu’elles partagent avec le panneau, et un ancien nom d’hôte du panneau n’est plus servi par une route générique.',
        'Un shell de l’hôte ouvert se ferme quand son utilisateur n’est plus admin, et réinitialiser le mot de passe du propriétaire depuis le serveur révoque aussi les jetons d’API.',
        'Nouveaux guides : premier déploiement, sauvegardes et restauration, récupération par SSH, et sécurité.',
      ],
      ar: [
        'الأمان: لم يعد بإمكان المشرف (maintainer) ربط وحدات تخزين اللوحة نفسها، ولا تعديل تطبيق يربط مسارًا من الخادم (مثل مقبس Docker) أو فتح طرفيته؛ هذا للمالك أو للمسؤول.',
        'لم تعد التطبيقات قادرة على تزييف حركة الشبكة التي تتشاركها مع اللوحة، ولا يُخدَم اسم مضيف قديم للوحة عبر مسار عام (*).',
        'تُغلق صدفة الخادم المفتوحة حين لا يعود مستخدمها مسؤولاً، وإعادة تعيين كلمة مرور المالك من الخادم تُبطل رموز API أيضًا.',
        'أدلة جديدة: أول نشر، النسخ الاحتياطي والاستعادة، الاسترداد عبر SSH، والأمان.',
      ],
      es: [
        'Seguridad: un mantenedor ya no puede montar los volúmenes del propio panel, ni cambiar una app que monta una ruta del host (como el socket de Docker) o abrir su terminal; lo hace el propietario o un administrador.',
        'Las apps ya no pueden falsear el tráfico de la red que comparten con el panel, y un nombre de host que tuvo el panel no lo sirve una ruta comodín.',
        'Un shell del servidor abierto se cierra cuando su usuario deja de ser administrador, y restablecer la contraseña del propietario desde el servidor también revoca los tokens de API.',
        'Guías nuevas: primer despliegue, copias de seguridad y restauración, recuperación por SSH, y seguridad.',
      ],
    },
  },
  {
    version: '0.31.0',
    date: '2026-11-20',
    changes: {
      en: [
        'Deploy on push: a Git app can deploy only when chosen paths change (Settings → Deploy webhook), and a new GitHub App connection reports pushes itself, with no webhook per repository.',
        'Host access: a host shell closes after a time without input (Settings → Security), a passkey can confirm instead of the password, and a cron script that starts with #! runs with that interpreter.',
        'Databases: Sync with server lists the databases, users and permissions made outside the panel.',
        '“Changes not deployed” also follows project variables, database references and other apps’ addresses. The Overview keeps 30 days of host history.',
        'Errors from the server and the panel’s lines in deployment logs follow the interface language.',
      ],
      fr: [
        'Déploiement au push : une app Git peut ne se déployer que si des chemins choisis changent (Paramètres → Webhook de déploiement), et une nouvelle connexion GitHub App signale elle-même les pushs, sans webhook par dépôt.',
        'Accès à l’hôte : un shell de l’hôte se ferme après un temps sans saisie (Paramètres → Sécurité), une clé d’accès peut confirmer à la place du mot de passe, et un script cron qui commence par #! s’exécute avec cet interpréteur.',
        'Bases de données : « Synchroniser avec le serveur » liste les bases, utilisateurs et permissions créés hors du panneau.',
        '« Modifications non déployées » suit aussi les variables du projet, les références de base de données et les adresses des autres apps. La vue d’ensemble garde 30 jours d’historique du serveur.',
        'Les erreurs du serveur et les lignes du panneau dans les journaux de déploiement suivent la langue de l’interface.',
      ],
      ar: [
        'النشر عند الدفع: يمكن لتطبيق Git ألا يُنشر إلا عند تغيّر مسارات محددة (الإعدادات ← Webhook النشر)، واتصال GitHub App الجديد يُبلغ عن عمليات الدفع بنفسه دون webhook لكل مستودع.',
        'الوصول إلى الخادم: تُغلق صدفة الخادم بعد مدة بلا إدخال (الإعدادات ← الأمان)، ويمكن التأكيد بمفتاح مرور بدل كلمة المرور، وسكربت cron الذي يبدأ بـ #! يُنفَّذ بذلك المفسّر.',
        'قواعد البيانات: «المزامنة مع الخادم» تسرد القواعد والمستخدمين والصلاحيات المنشأة خارج اللوحة.',
        '«تغييرات غير منشورة» تتبع أيضًا متغيرات المشروع ومراجع قواعد البيانات وعناوين التطبيقات الأخرى. النظرة العامة تحفظ 30 يومًا من سجل الخادم.',
        'أخطاء الخادم وسطور اللوحة في سجلات النشر تتبع لغة الواجهة.',
      ],
      es: [
        'Despliegue al hacer push: una app Git puede desplegarse solo cuando cambian las rutas elegidas (Ajustes → Webhook de despliegue), y una conexión GitHub App nueva avisa ella misma de los pushes, sin webhook por repositorio.',
        'Acceso al servidor: un shell del servidor se cierra tras un tiempo sin entrada (Ajustes → Seguridad), una llave de acceso puede confirmar en lugar de la contraseña, y un script cron que empieza por #! se ejecuta con ese intérprete.',
        'Bases de datos: «Sincronizar con el servidor» lista las bases, usuarios y permisos creados fuera del panel.',
        '«Cambios sin desplegar» sigue también las variables del proyecto, las referencias de bases de datos y las direcciones de otras apps. El resumen guarda 30 días de historial del servidor.',
        'Los errores del servidor y las líneas del panel en los registros de despliegue siguen el idioma de la interfaz.',
      ],
    },
  },
  {
    version: '0.30.0',
    date: '2026-11-19',
    changes: {
      en: [
        'Security: a maintainer can no longer mount host paths, pick a Buildpacks builder image, change the panel domain, apply updates, or manage notification channels, storage and registry settings: an owner or an admin does. The pages hide those controls for maintainers.',
        'The proxy tells the panel the real client address with a secret, so containers on the same network cannot fake it to get around the sign-in rate limit.',
        'Git hosts, GitLab and S3 on private addresses need an admin; webhooks and Git hosts no longer follow redirects.',
        'Content-Security-Policy and HSTS headers; deploy-hook tokens are hidden in the panel log.',
      ],
      fr: [
        'Sécurité : un mainteneur ne peut plus monter des chemins de l’hôte, choisir une image de builder Buildpacks, changer le domaine du panneau, appliquer des mises à jour ni gérer les canaux de notification, le stockage et le registre : cela revient au propriétaire ou à un admin. Les pages masquent ces commandes aux mainteneurs.',
        'Le proxy transmet l’adresse réelle du client au panneau avec un secret : un conteneur du même réseau ne peut plus la falsifier pour contourner la limite de connexions.',
        'Les hôtes Git, GitLab et S3 sur des adresses privées demandent un admin ; les webhooks et les hôtes Git ne suivent plus les redirections.',
        'En-têtes Content-Security-Policy et HSTS ; les jetons de déploiement sont masqués dans le journal du panneau.',
      ],
      ar: [
        'الأمان: لم يعد بإمكان المشرف (maintainer) ربط مسارات المضيف أو اختيار صورة Buildpacks أو تغيير نطاق اللوحة أو تطبيق التحديثات أو إدارة قنوات الإشعارات والتخزين والسجل؛ هذا للمالك أو للمسؤول. تخفي الصفحات هذه الأزرار عن المشرفين.',
        'يمرّر الوكيل عنوان العميل الحقيقي إلى اللوحة بسر، فلا تستطيع الحاويات على الشبكة نفسها تزييفه للالتفاف على حدّ محاولات الدخول.',
        'مضيفات Git وGitLab وS3 على عناوين خاصة تتطلب مسؤولاً؛ ولا تتبع خطافات الويب ومضيفات Git عمليات إعادة التوجيه.',
        'ترويستا Content-Security-Policy وHSTS؛ ورموز خطاف النشر مخفية في سجل اللوحة.',
      ],
      es: [
        'Seguridad: un mantenedor ya no puede montar rutas del host, elegir una imagen de builder de Buildpacks, cambiar el dominio del panel, aplicar actualizaciones ni gestionar canales de notificación, almacenamiento y registro: lo hace el propietario o un administrador. Las páginas ocultan esos controles a los mantenedores.',
        'El proxy pasa al panel la dirección real del cliente con un secreto, así que un contenedor de la misma red ya no puede falsearla para esquivar el límite de inicios de sesión.',
        'Los hosts Git, GitLab y S3 en direcciones privadas requieren un administrador; los webhooks y los hosts Git ya no siguen redirecciones.',
        'Cabeceras Content-Security-Policy y HSTS; los tokens de despliegue se ocultan en el registro del panel.',
      ],
    },
  },
  {
    version: '0.29.0',
    date: '2026-11-19',
    changes: {
      en: [
        'Three more builders for Git apps: Nixpacks, Buildpacks (Heroku by default) and Static sites served by Caddy.',
        'Static sites: an optional build command, an output folder and a single-page app option.',
        'PHP apps built by Railpack get the MySQL and PostgreSQL drivers: a build-time variable is added on the first build, yours to edit.',
        'Pages have a little less padding.',
      ],
      fr: [
        'Trois builders de plus pour les apps Git : Nixpacks, Buildpacks (Heroku par défaut) et les sites statiques servis par Caddy.',
        'Sites statiques : une commande de build facultative, un dossier de sortie et une option application monopage.',
        'Les apps PHP construites par Railpack ont les pilotes MySQL et PostgreSQL : une variable de build est ajoutée au premier build, modifiable ensuite.',
        'Les pages ont un peu moins de marge.',
      ],
      ar: [
        'ثلاث أدوات بناء إضافية لتطبيقات Git: Nixpacks وBuildpacks (Heroku افتراضياً) والمواقع الثابتة التي يقدّمها Caddy.',
        'المواقع الثابتة: أمر بناء اختياري، مجلد مخرجات، وخيار تطبيق من صفحة واحدة.',
        'تطبيقات PHP التي يبنيها Railpack تحصل على مشغّلات MySQL وPostgreSQL: يُضاف متغير وقت البناء عند أول بناء، ويمكنك تعديله.',
        'هوامش الصفحات أصغر قليلاً.',
      ],
      es: [
        'Tres compiladores más para apps Git: Nixpacks, Buildpacks (Heroku por defecto) y sitios estáticos servidos por Caddy.',
        'Sitios estáticos: un comando de compilación opcional, una carpeta de salida y una opción de aplicación de una sola página.',
        'Las apps PHP compiladas por Railpack tienen los controladores de MySQL y PostgreSQL: se añade una variable de compilación en la primera compilación, que puedes editar.',
        'Las páginas tienen un poco menos de margen.',
      ],
    },
  },
  {
    version: '0.28.0',
    date: '2026-11-18',
    changes: {
      en: [
        'Built-in storage: access keys limited to one bucket, read only or read & write, for your apps and scripts.',
        'The root storage credentials are no longer shown; give each app its own key instead.',
        'The Storage page is split into Overview, Buckets and Access keys tabs.',
        'The setup guide has new steps for storage, a registry and notifications.',
        'Git connections, API tokens, build limits and the panel domain open in side sheets.',
      ],
      fr: [
        "Stockage intégré : des clés d'accès limitées à un bucket, en lecture seule ou en lecture et écriture, pour vos applications et scripts.",
        "Les identifiants root du stockage ne sont plus affichés ; donnez plutôt à chaque application sa propre clé.",
        "La page Stockage est découpée en onglets : Vue d'ensemble, Buckets et Clés d'accès.",
        'Le guide de configuration a de nouvelles étapes pour le stockage, un registre et les notifications.',
        'Les connexions Git, les jetons API, les limites de build et le domaine du panneau s’ouvrent dans des panneaux latéraux.',
      ],
      ar: [
        'التخزين المدمج: مفاتيح وصول محدودة بحاوية واحدة، للقراءة فقط أو للقراءة والكتابة، لتطبيقاتك وسكربتاتك.',
        'لم تعد بيانات الدخول الجذرية للتخزين تُعرض؛ أعطِ كل تطبيق مفتاحه الخاص بدلاً من ذلك.',
        'صفحة التخزين مقسّمة إلى تبويبات: نظرة عامة، الحاويات، مفاتيح الوصول.',
        'دليل الإعداد فيه خطوات جديدة للتخزين والسجل والإشعارات.',
        'اتصالات Git ورموز API وحدود البناء ونطاق اللوحة تُفتح في لوحات جانبية.',
      ],
      es: [
        'Almacenamiento integrado: claves de acceso limitadas a un bucket, de solo lectura o de lectura y escritura, para tus aplicaciones y scripts.',
        'Las credenciales root del almacenamiento ya no se muestran; da a cada aplicación su propia clave.',
        'La página Almacenamiento se divide en pestañas: Resumen, Buckets y Claves de acceso.',
        'La guía de configuración tiene pasos nuevos para el almacenamiento, un registro y las notificaciones.',
        'Las conexiones Git, los tokens de API, los límites de build y el dominio del panel se abren en paneles laterales.',
      ],
    },
  },
  {
    version: '0.27.0',
    date: '2026-11-18',
    changes: {
      en: [
        'Cron jobs: schedule bash scripts on the server from the main menu, instead of crontab -e.',
        'The host terminal asks for your password before a shell opens.',
        'The host terminal can open as a chosen user instead of root, and can be switched off in Settings → Security.',
        'The whole panel is more compact.',
        'Theme previews show the new Overview.',
        'This menu: what changed in each version.',
      ],
      fr: [
        'Tâches cron : planifiez des scripts bash sur le serveur depuis le menu principal, au lieu de crontab -e.',
        'Le terminal de l’hôte demande votre mot de passe avant d’ouvrir un shell.',
        'Le terminal de l’hôte peut s’ouvrir avec un utilisateur choisi plutôt que root, et se désactive dans Paramètres → Sécurité.',
        'Tout le panneau est plus compact.',
        'Les aperçus des thèmes montrent la nouvelle Vue d’ensemble.',
        'Ce menu : ce qui a changé dans chaque version.',
      ],
      ar: [
        'مهام cron: جدولة سكربتات Bash على الخادم من القائمة الرئيسية بدل crontab -e.',
        'طرفية الخادم تطلب كلمة المرور قبل فتح الصدفة.',
        'يمكن فتح طرفية الخادم بمستخدم تختاره بدل root، ويمكن إيقافها من الإعدادات ← الأمان.',
        'اللوحة كلها أصبحت أكثر إحكامًا.',
        'معاينات السمات تعرض صفحة النظرة العامة الجديدة.',
        'هذه القائمة: ما تغيّر في كل إصدار.',
      ],
      es: [
        'Tareas cron: programa scripts de bash en el servidor desde el menú principal, en lugar de crontab -e.',
        'El terminal del host pide tu contraseña antes de abrir un shell.',
        'El terminal del host puede abrirse con un usuario elegido en lugar de root, y se desactiva en Ajustes → Seguridad.',
        'Todo el panel es más compacto.',
        'Las vistas previas de los temas muestran el nuevo Resumen.',
        'Este menú: qué cambió en cada versión.',
      ],
    },
  },
  {
    version: '0.26.0',
    date: '2026-11-18',
    changes: {
      en: [
        'Users and roles: owner, admin and maintainer.',
        'Invite people from Settings → Users with a one-time link valid 7 days.',
        'Maintainers create, deploy and configure, but cannot delete.',
        'Git connections, Backup and API tokens moved from Settings to the main menu.',
      ],
      fr: [
        'Utilisateurs et rôles : propriétaire, administrateur et mainteneur.',
        'Invitez des personnes depuis Paramètres → Utilisateurs avec un lien à usage unique valable 7 jours.',
        'Les mainteneurs créent, déploient et configurent, mais ne peuvent pas supprimer.',
        'Connexions Git, Sauvegarde et Jetons d’API sont passés des Paramètres au menu principal.',
      ],
      ar: [
        'المستخدمون والأدوار: مالك ومدير ومشرف صيانة.',
        'ادعُ أشخاصًا من الإعدادات ← المستخدمون برابط يُستعمل مرة واحدة وصالح 7 أيام.',
        'مشرفو الصيانة ينشئون وينشرون ويضبطون، لكن لا يستطيعون الحذف.',
        'اتصالات Git والنسخ الاحتياطي ورموز API انتقلت من الإعدادات إلى القائمة الرئيسية.',
      ],
      es: [
        'Usuarios y roles: propietario, administrador y mantenedor.',
        'Invita a personas desde Ajustes → Usuarios con un enlace de un solo uso válido 7 días.',
        'Los mantenedores crean, despliegan y configuran, pero no pueden eliminar.',
        'Conexiones Git, Copia de seguridad y Tokens de API pasaron de Ajustes al menú principal.',
      ],
    },
  },
  {
    version: '0.25.0',
    date: '2026-11-18',
    changes: {
      en: [
        'A new app has a page of its own, with four sources: image, Git repository, Compose file or template.',
        '41 templates: WordPress, Gitea, Keycloak, n8n, Grafana, Nextcloud, Redis and more.',
        'Paste a Compose file: each service becomes an app, with notes on what changed.',
        'Apps of a project reach each other by name: ${app.NAME.HOST} and ${app.NAME.PORT}.',
        'An app says when its settings changed since the running deployment.',
      ],
      fr: [
        'Une nouvelle application a sa propre page, avec quatre sources : image, dépôt Git, fichier Compose ou modèle.',
        '41 modèles : WordPress, Gitea, Keycloak, n8n, Grafana, Nextcloud, Redis et d’autres.',
        'Collez un fichier Compose : chaque service devient une application, avec des notes sur ce qui a changé.',
        'Les applications d’un projet se joignent par leur nom : ${app.NAME.HOST} et ${app.NAME.PORT}.',
        'Une application signale que ses réglages ont changé depuis le déploiement en cours.',
      ],
      ar: [
        'للتطبيق الجديد صفحة خاصة به، بأربعة مصادر: صورة، مستودع Git، ملف Compose أو قالب.',
        '41 قالبًا: WordPress وGitea وKeycloak وn8n وGrafana وNextcloud وRedis وغيرها.',
        'الصق ملف Compose: كل خدمة تصير تطبيقًا، مع ملاحظات عمّا تغيّر.',
        'تطبيقات المشروع تصل إلى بعضها بالاسم: ${app.NAME.HOST} و${app.NAME.PORT}.',
        'التطبيق يُعلمك حين تتغيّر إعداداته منذ النشر الجاري.',
      ],
      es: [
        'Una app nueva tiene su propia página, con cuatro orígenes: imagen, repositorio Git, archivo Compose o plantilla.',
        '41 plantillas: WordPress, Gitea, Keycloak, n8n, Grafana, Nextcloud, Redis y más.',
        'Pega un archivo Compose: cada servicio se convierte en una app, con notas sobre lo que cambió.',
        'Las apps de un proyecto se alcanzan por nombre: ${app.NAME.HOST} y ${app.NAME.PORT}.',
        'Una app avisa cuando sus ajustes cambiaron desde el despliegue en ejecución.',
      ],
    },
  },
]
