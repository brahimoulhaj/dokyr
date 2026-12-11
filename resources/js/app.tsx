import '@fontsource/jetbrains-mono/400.css';
import '@fontsource/jetbrains-mono/500.css';
import '@fontsource/silkscreen/400.css';
import '@fontsource/ibm-plex-sans-arabic/arabic-400.css';
import '@fontsource/ibm-plex-sans-arabic/arabic-500.css';
import '../css/app.css';
import '@legacy/lib/theme';
import '@legacy/lib/i18n';
import { createInertiaApp } from '@inertiajs/react';

import { reverbLiveTransport } from '@/lib/reverb';

void createInertiaApp({
    serverHead: true,
    live: reverbLiveTransport(),
    progress: {
        color: '#9ece6a',
    },
});
