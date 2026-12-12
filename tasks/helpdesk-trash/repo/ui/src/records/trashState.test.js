import { describe, expect, test } from "vitest";
import { purgeCountdown, trashListParams } from "./trashState.js";

describe("trashListParams", () => {
    test("active records need no extra query params", () => {
        expect(trashListParams("active")).toEqual({});
    });
});

describe("purgeCountdown", () => {
    test("counts whole days until the purge", () => {
        const now = new Date("2026-03-10T12:00:00.000Z");

        expect(purgeCountdown("2026-03-08 12:00:00.000Z", 30, now)).toBe("purged in 28 days");
    });
});
