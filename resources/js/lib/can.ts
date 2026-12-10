import { usePage } from '@inertiajs/react';

import type { SharedProps } from '@/types';

// What the signed-in user's role allows, as web/src/lib/roles.ts has it. The server
// enforces the same rules; this only keeps the interface from offering what would be refused.
export function useCan() {
    const user = usePage<SharedProps>().props.auth.user;
    const role = user?.role;
    const admin = role === 'owner' || role === 'admin';

    return {
        serverOwner: role === 'owner' && !!user?.platform_admin,
        manageUsers: role === 'owner',
        admin,
        remove: admin,
    };
}
