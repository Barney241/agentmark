const DAY_MS = 24 * 60 * 60 * 1000;

export const TRASH_MODES = ["active", "only"];

export function trashListParams(mode) {
    if (mode === "only") {
        return { trashed: "only" };
    }

    return {};
}

export function purgeCountdown(trashed, retentionDays, now = new Date()) {
    const purgeAt = new Date(trashed).getTime() + retentionDays * DAY_MS;
    const days = Math.round((purgeAt - now.getTime()) / DAY_MS);

    return days === 1 ? "purged in 1 day" : `purged in ${days} days`;
}
