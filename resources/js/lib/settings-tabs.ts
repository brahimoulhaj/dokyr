import { useT } from '@/lib/i18n';

import { useCan } from '@/lib/can';

export const settingsTabs = [
    'general',
    'security',
    'users',
    'teams',
    'servers',
    'builds',
    'storage',
    'notifications',
] as const;

export type SettingsTab = (typeof settingsTabs)[number];

/** The settings sections the signed-in user's role may open: users are the owner's. */
export function useSettingsTabs(): SettingsTab[] {
    const can = useCan();
    return settingsTabs.filter((tab) => (tab === 'servers' ? can.serverOwner : tab !== 'users' || can.manageUsers));
}

/** The name of each settings section, for the settings page's tabs and the sidebar. */
export function useSettingsTabLabels(): Record<SettingsTab, string> {
    const t = useT();
    return {
        general: t.settings.general,
        security: t.security.title,
        users: t.users.title,
        teams: t.orgs.title,
        servers: t.servers.title,
        builds: t.settingsBuilds.title,
        storage: t.settingsStorage.title,
        notifications: t.settingsNotifications.title,
    };
}
