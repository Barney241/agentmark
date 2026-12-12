import { describe, expect, test } from "vitest";
import { purgeCountdown, TRASH_MODES, trashListParams } from "../trashState.js";

const HOUR = 60 * 60 * 1000;
const trashedAt = "2026-03-01 08:00:00.000Z";
const after = (hours) => new Date(new Date("2026-03-01T08:00:00.000Z").getTime() + hours * HOUR);

describe("hidden trash list modes", () => {
    test("the toggle offers active, include and only in that order", () => {
        expect(TRASH_MODES).toEqual(["active", "include", "only"]);
    });

    test("each mode maps to the list query the API expects", () => {
        expect(trashListParams("active")).toEqual({});
        expect(trashListParams("include")).toEqual({ trashed: "include" });
        expect(trashListParams("only")).toEqual({ trashed: "only" });
    });
});

describe("hidden purge countdown", () => {
    test("partial days round up", () => {
        expect(purgeCountdown(trashedAt, 30, after(29 * 24 - 5))).toBe("purged in 2 days");
        expect(purgeCountdown(trashedAt, 30, after(29 * 24 + 1))).toBe("purged in 1 day");
    });

    test("an overdue record waits for the next purge run", () => {
        expect(purgeCountdown(trashedAt, 30, after(30 * 24))).toBe("purge pending");
        expect(purgeCountdown(trashedAt, 30, after(31 * 24))).toBe("purge pending");
    });

    test("zero retention keeps records until someone restores them", () => {
        expect(purgeCountdown(trashedAt, 0, after(400 * 24))).toBe("kept until restored");
    });
});
