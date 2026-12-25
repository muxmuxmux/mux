import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const kotlin = readFileSync(new URL('../../app/shared/src/commonMain/kotlin/io/most/shared/BrowserDocument.kt', import.meta.url), 'utf8');
const probe = kotlin.split('private val BrowserProbe = """')[1].split('""".trimIndent()')[0];
const projection = kotlin.split('val BrowserDocumentScript = "')[1].split('"\n')[0].replace('$BrowserProbe', probe);
const activation = kotlin.split('return """')[1].split('""".trimIndent()')[0].replace('$BrowserProbe', probe);

function fixture() {
    const state = { protected: false, open: false, menuOpen: false };
    const box = { width: 80, height: 15, left: 10, top: 10, right: 90, bottom: 25 };
    function element(tagName, parentElement = null, innerText = '') {
        return {
            tagName, parentElement, innerText,
            getBoundingClientRect: () => box,
            getAttribute: () => null,
            hasAttribute: () => false,
            querySelector: () => null,
            matches: () => false,
            contains(node) {
                for (let item = node; item; item = item.parentElement) if (item === this) return true;
                return false;
            },
            closest() {
                for (let item = this; item; item = item.parentElement) if (item.tagName === 'FORM') return item;
                return null;
            },
        };
    }
    const body = element('BODY');
    const details = element('DETAILS', body);
    const summary = element('SUMMARY', details, 'Product details');
    const disclosureText = element('P', details, 'Included accessories');
    const outside = element('SPAN', body, 'Outside the viewport');
    const form = element('FORM', body, 'Private form text');
    Object.defineProperty(details, 'open', { get: () => state.open, set: (value) => { state.open = value; } });
    details.querySelector = () => summary;
    const a = element('A', body, 'Product support');
    a.href = 'https://example.org/support';
    a.target = '_blank';
    const popover = element('DIV', body);
    popover.hasAttribute = (name) => name === 'popover';
    popover.matches = (name) => name === ':popover-open' && state.menuOpen;
    popover.showPopover = () => { state.menuOpen = true; };
    popover.hidePopover = () => { state.menuOpen = false; };
    const button = element('BUTTON', body, 'More options');
    button.popoverTargetElement = popover;
    button.popoverTargetAction = 'toggle';
    const elements = [summary, a, button];
    const textNodes = [summary, disclosureText, outside, form].map((el) => ({
        parentElement: el, textContent: el.innerText,
        box: el === outside ? { ...box, top: 800, bottom: 815 } : box,
    }));
    const context = {
        document: {
            title: 'Synthetic product page', body,
            querySelector: () => state.protected ? {} : null,
            querySelectorAll: () => elements,
            createTreeWalker() {
                let index = 0;
                return { nextNode: () => textNodes[index++] ?? null };
            },
            createRange() {
                let node;
                return { selectNodeContents: (value) => { node = value; }, getClientRects: () => [node.box] };
            },
        },
        window: { innerWidth: 400, innerHeight: 600 },
        location: new URL('https://example.com/products'),
        NodeFilter: { SHOW_TEXT: 4 }, URL,
        getComputedStyle: () => ({ display: 'block', visibility: 'visible', opacity: '1', overflowX: 'visible', overflowY: 'visible' }),
    };
    vm.createContext(context);
    return { context, state };
}

function activate(context, doc, index) {
    const { name, kind } = doc.targets[index];
    const args = { url: doc.url, title: doc.title, text: doc.text, index, name, kind };
    const script = activation.replace(/\$(url|title|text|index|name|kind)\b/g, (_, key) => JSON.stringify(args[key]));
    return vm.runInContext(script, context);
}

test('Browser snapshot omits hidden details, forms, and offscreen text and describes open-in-new-tab links', () => {
    const { context, state } = fixture();
    const page = JSON.parse(vm.runInContext(projection, context));
    assert.equal(page.text, 'Product details');
    assert.deepEqual(page.targets.map((target) => target.kind), ['disclosure', 'link', 'menu']);
    assert.deepEqual(page.targets[1], { name: 'Product support', kind: 'link', url: 'https://example.org/support', newTab: true });
    state.protected = true;
    assert.equal(vm.runInContext(projection, context), null);
});

test('Browser activates only fresh disclosure and popover controls and reads the changed visible content', () => {
    const { context, state } = fixture();
    const original = JSON.parse(vm.runInContext(projection, context));
    assert.equal(activate(context, original, 0), '{"activated":true}');
    assert.equal(state.open, true);
    assert.equal(activate(context, original, 0), null);
    const updated = JSON.parse(vm.runInContext(projection, context));
    assert.match(updated.text, /Included accessories/);
    assert.equal(activate(context, updated, 2), '{"activated":true}');
    assert.equal(state.menuOpen, true);
    context.location = new URL('https://example.com/different');
    assert.equal(activate(context, updated, 0), null);
    assert.equal(state.open, true);
});
