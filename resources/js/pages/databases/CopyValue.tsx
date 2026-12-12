import { useState } from 'react';
import { Button, ErrorNote } from '@/components/ui';
import { useT } from '@/lib/i18n';
export function CopyValue({ value }: { value: string }) {
    const t = useT();
    const [copied, setCopied] = useState(false);
    const [failed, setFailed] = useState(false);
    return (
        <div className="flex items-center gap-2">
            <code dir="ltr" className="min-w-0 flex-1 break-all border border-line bg-bg px-3 py-2 font-mono text-xs">
                {value}
            </code>
            <Button
                type="button"
                variant="ghost"
                onClick={async () => {
                    try {
                        await navigator.clipboard.writeText(value);
                        setCopied(true);
                        setFailed(false);
                    } catch {
                        setFailed(true);
                    }
                }}
            >
                {copied ? t.common.copied : t.common.copy}
            </Button>
            {failed && <ErrorNote>{t.databases.copyFailed}</ErrorNote>}
        </div>
    );
}
