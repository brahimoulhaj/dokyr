import { getDomain } from 'tldts';

export function rootDomain(host: string) {
    const bare = host.replace(/^\*\./, '');
    return getDomain(bare, { allowPrivateDomains: true }) ?? bare;
}

export function groupDomains(hosts: Map<string, Set<string>>, routes: Map<string, number>) {
    const groups = new Map<string, { children: string[]; routes: number; labels: Set<string> }>();
    for (const [host, labels] of hosts) {
        const domain = rootDomain(host);
        const group = groups.get(domain) ?? { children: [], routes: 0, labels: new Set<string>() };
        if (host !== domain) group.children.push(host);
        group.routes += routes.get(host) ?? 0;
        for (const label of labels) group.labels.add(label);
        groups.set(domain, group);
    }
    return groups;
}
