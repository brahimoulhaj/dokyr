import { Head, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { PageHeader } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import type { SharedProps } from '@/types';

// A placeholder until the overview screen is ported.
export default function Dashboard() {
    const { auth } = usePage<SharedProps>().props;
    const t = useT();

    return (
        <>
            <Head title={t.shell.overview} />
            <PageHeader title={t.shell.overview} subtitle={auth.team?.name} />
        </>
    );
}

Dashboard.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;
