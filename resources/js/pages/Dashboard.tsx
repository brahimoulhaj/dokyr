import { Head, router, usePage } from '@inertiajs/react';

import { Badge, Button, PageHeader } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import type { SharedProps } from '@/types';

// A placeholder home until the overview screen is ported.
export default function Dashboard() {
    const { name, auth } = usePage<SharedProps>().props;
    const t = useT();

    return (
        <>
            <Head title={name} />
            <main className="mx-auto max-w-3xl space-y-6 p-6">
                <PageHeader
                    title={name}
                    subtitle={auth.user?.email}
                    actions={
                        <Button variant="ghost" onClick={() => router.post('/logout')}>
                            {t.shell.signOut}
                        </Button>
                    }
                />
                {auth.user && <Badge>{auth.user.role}</Badge>}
            </main>
        </>
    );
}
