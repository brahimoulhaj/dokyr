// Texts of the new app page shared by its sources: the summary card and the buttons.

export const en = {
  summary: 'Summary',
  none: 'None',
  createAndDeploy: 'Create and deploy',
  createOnly: 'Create only',
  deployRefused: (name: string) => `${name} was created, but could not be deployed`,
}

export const fr: typeof en = {
  summary: 'Résumé',
  none: 'Aucun',
  createAndDeploy: 'Créer et déployer',
  createOnly: 'Créer seulement',
  deployRefused: (name) => `${name} a été créée, mais n’a pas pu être déployée`,
}

export const ar: typeof en = {
  summary: 'الملخص',
  none: 'لا شيء',
  createAndDeploy: 'إنشاء ونشر',
  createOnly: 'إنشاء فقط',
  deployRefused: (name) => `أُنشئ ${name}، لكن تعذّر نشره`,
}

export const es: typeof en = {
  summary: 'Resumen',
  none: 'Ninguno',
  createAndDeploy: 'Crear y desplegar',
  createOnly: 'Solo crear',
  deployRefused: (name) => `${name} se ha creado, pero no se ha podido desplegar`,
}
