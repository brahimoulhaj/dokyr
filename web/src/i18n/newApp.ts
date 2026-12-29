// Texts of the new app page shared by its sources: the summary card, the folded settings and the buttons.

export const en = {
  summary: 'Summary',
  advanced: 'Advanced',
  advancedImage: 'variables, port, limits, network',
  advancedGit: 'variables, port, build, limits, network',
  none: 'None',
  createAndDeploy: 'Create and deploy',
  createOnly: 'Create only',
  deployRefused: (name: string) => `${name} was created, but could not be deployed`,
}

export const fr: typeof en = {
  summary: 'Résumé',
  advanced: 'Avancé',
  advancedImage: 'variables, port, limites, réseau',
  advancedGit: 'variables, port, build, limites, réseau',
  none: 'Aucun',
  createAndDeploy: 'Créer et déployer',
  createOnly: 'Créer seulement',
  deployRefused: (name) => `${name} a été créée, mais n’a pas pu être déployée`,
}

export const ar: typeof en = {
  summary: 'الملخص',
  advanced: 'متقدم',
  advancedImage: 'المتغيرات، المنفذ، الحدود، الشبكة',
  advancedGit: 'المتغيرات، المنفذ، البناء، الحدود، الشبكة',
  none: 'لا شيء',
  createAndDeploy: 'إنشاء ونشر',
  createOnly: 'إنشاء فقط',
  deployRefused: (name) => `أُنشئ ${name}، لكن تعذّر نشره`,
}

export const es: typeof en = {
  summary: 'Resumen',
  advanced: 'Avanzado',
  advancedImage: 'variables, puerto, límites, red',
  advancedGit: 'variables, puerto, build, límites, red',
  none: 'Ninguno',
  createAndDeploy: 'Crear y desplegar',
  createOnly: 'Solo crear',
  deployRefused: (name) => `${name} se ha creado, pero no se ha podido desplegar`,
}
