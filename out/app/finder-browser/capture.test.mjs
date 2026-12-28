import assert from "node:assert/strict";
import { test } from "node:test";
import { finderCapture, finderPage, readFinderSelection } from "./capture.mjs";

const google = finderPage("https://www.google.com/android/find/?authuser=1");
const apple = finderPage("https://www.icloud.com/find/#devices");

test("only the exact locator dashboard paths qualify", () => {
    assert.equal(google.provider, "googlefindhub");
    assert.equal(apple.provider, "applefindmy");
    for (const address of [
        "https://www.google.com/android/find/about",
        "https://accounts.google.com/android/find/",
        "https://www.icloud.com/mail/",
        "https://www.icloud.com/find/report",
        "https://www.icloud.com.example.org/find/",
        "https://name@www.icloud.com/find/",
        "http://www.google.com/android/find/",
        "https://www.google.com:8443/android/find/",
    ]) assert.equal(finderPage(address), null, address);
});

test("navigation away prevents reading any selection", () => {
    globalThis.location = new URL("https://www.google.com/android/find/about");
    globalThis.window = { getSelection: () => assert.fail("read outside the approved dashboard") };
    assert.equal(readFinderSelection(google.origin, google.path), null);
});

test("the extractor reads one visible highlighted range only", () => {
    globalThis.location = new URL("https://www.icloud.com/find/");
    const node = {
        nodeType: 1,
        closest: () => null,
        querySelectorAll: () => [],
    };
    const rect = { width: 10, height: 10, left: 4, right: 14, top: 7, bottom: 17 };
    const selection = {
        rangeCount: 1,
        isCollapsed: false,
        getRangeAt: () => range,
        toString: () => "Fixture laptop\nOffline",
    };
    const range = {
        commonAncestorContainer: node,
        getClientRects: () => [rect],
        intersectsNode: () => false,
    };
    globalThis.document = { body: { contains: element => element === node } };
    globalThis.window = {
        getSelection: () => selection,
        innerHeight: 80,
        innerWidth: 80,
        getComputedStyle: () => ({ visibility: "visible", display: "block", opacity: "1" }),
    };
    assert.equal(readFinderSelection(apple.origin, apple.path), "Fixture laptop\nOffline");
    selection.isCollapsed = true;
    assert.equal(readFinderSelection(apple.origin, apple.path), null);
    selection.isCollapsed = false;
    range.getClientRects = () => [rect, { ...rect, top: 90, bottom: 100 }];
    assert.equal(readFinderSelection(apple.origin, apple.path), null);
    range.getClientRects = () => [rect];
    node.querySelectorAll = () => [{}];
    range.intersectsNode = () => true;
    assert.equal(readFinderSelection(apple.origin, apple.path), null);
    range.intersectsNode = () => false;
    window.getComputedStyle = () => ({ visibility: "hidden", display: "block", opacity: "1" });
    assert.equal(readFinderSelection(apple.origin, apple.path), null);
});

test("capture contains only the provider and bounded selected text", () => {
    assert.deepEqual(JSON.parse(finderCapture(google.provider, "Fixture phone\nOnline")), {
        type: "mux.finder.selection", version: 1, provider: "googlefindhub", text: "Fixture phone\nOnline",
    });
    assert.equal(finderCapture(apple.provider, "\u0000Fixture laptop"), null);
    assert.equal(finderCapture(apple.provider, "x".repeat(321)), null);
    assert.equal(finderCapture("example", "Fixture laptop"), null);
});
