import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { runInNewContext } from 'node:vm';

// Exercise the renderer code shipped by ExportBrowser.kt. The fixture supplies Kotlin
// interpolation values and a bounded fake DOM, without substituting browser decision logic.
const kotlin = readFileSync(new URL('../../main/kotlin/io/most/app/ExportBrowser.kt', import.meta.url), 'utf8');
const linkedInKotlin = readFileSync(new URL('../../main/kotlin/io/most/app/LinkedInExportOptions.kt', import.meta.url), 'utf8');
const partsKotlin = readFileSync(new URL('../../main/kotlin/io/most/app/MetaArchiveParts.kt', import.meta.url), 'utf8');
const exportListKotlin = readFileSync(new URL('../../main/kotlin/io/most/app/ProviderExportList.kt', import.meta.url), 'utf8');
function rawString(marker, source = kotlin) {
    const offset = source.indexOf(marker);
    assert.ok(offset >= 0, `missing Kotlin template: ${marker}`);
    const content = source.slice(offset + marker.length);
    return content.slice(0, content.indexOf('"""'));
}
const partsScan = rawString('private val observe = """', partsKotlin);
const security = rawString('val securityPromptScript = """');
const controls = rawString('val controls = """').replace('$securityPromptScript', () => security);
const chooser = rawString('val facebookProfileChooserScript = """');
const exportList = rawString('private val observe = """', exportListKotlin)
    .replace('${ExportBrowser.facebookProfileChooserScript}', () => chooser)
    .replace('${ExportBrowser.securityPromptScript}', () => security);
const snapshot = rawString('fun snapshotScript(policy: ExportBrowserPolicy): String = """');
const activation = rawString('return """(function(){try{$controls\n${if (policy.inspectFacebookProfileChooser)');
const click = '(function(){try{$controls\n${if (policy.inspectFacebookProfileChooser)' + activation;
const policies = {
    Facebook: ['https://accountscenter.facebook.com/info_and_permissions/dyi/', 'Account:', true],
    Instagram: ['https://accountscenter.instagram.com/info_and_permissions/dyi/', 'Account:', false],
    LinkedIn: ['https://www.linkedin.com/mypreferences/d/download-my-data', 'Account:', false],
};
function render(template, fixture, options) {
    const { meta, prefix } = fixture;
    const script = template.replace(/\$\{if \(policy\.inspectFacebookProfileChooser\) ([^\n]+?) else "([^"\n]*)"\}/g,
        (_, positive, negative) => !meta ? negative : positive.startsWith('"') ? positive.slice(1, -1) : chooser)
        .replaceAll('${policy.inspectFacebookProfileChooser}', String(meta))
        .replaceAll('${JsonPrimitive(policy.accountLabelPrefix)}', () => JSON.stringify(prefix))
        .replaceAll('$controls', () => controls)
        .replaceAll('$check', () => JSON.stringify(options));
    assert.doesNotMatch(script, /\$(\{|controls|check|securityPromptScript)/);
    return runInNewContext(script, fixture.context, { timeout: 1000 });
}

// Only selectors and element operations used by the production templates are implemented.
class FixtureElement {
    children = [];
    clicks = 0;
    hidden = false;
    constructor(tag, text = '', attributes = {}) {
        this.tagName = tag.toUpperCase();
        this.text = text;
        this.attributes = attributes;
        this.type = attributes.type ?? (tag === 'button' ? 'button' : 'text');
        this.checked = attributes.checked;
        this.disabled = attributes.disabled === true;
        this.value = attributes.value ?? '';
        this.id = attributes.id;
    }
    append(child) {
        child.parentElement = this;
        this.children.push(child);
        return child;
    }
    get innerText() {
        return [this.text, ...this.children.filter(child => !child.hidden).map(child => child.innerText)]
            .filter(Boolean).join('\n');
    }
    getAttribute(attribute) { return this.attributes[attribute] ?? null; }
    contains(other) { return this === other || this.children.some(child => child.contains(other)); }
    matches(selector) {
        return selector.split(',').some(term => {
            if (term === '*') return true;
            const match = /^([a-z][a-z0-9]*)?(?:\[([\w-]+)(?:=([\w-]+))?\]|:not\(\[([\w-]+)\]\))?$/.exec(term);
            assert.ok(match, `unrecognized fixture selector: ${term}`);
            const [, tag, attribute, value, excluded] = match;
            return (!tag || this.tagName.toLowerCase() === tag) &&
                (!attribute || attribute in this.attributes && (!value || this.attributes[attribute] === value)) &&
                (!excluded || !(excluded in this.attributes));
        });
    }
    querySelectorAll(selector) {
        return this.children.flatMap(child => [
            ...(child.matches(selector) ? [child] : []), ...child.querySelectorAll(selector),
        ]);
    }
    closest(selector) {
        for (let node = this; node; node = node.parentElement) if (node.matches(selector)) return node;
        return null;
    }
    getBoundingClientRect() {
        for (let node = this; node; node = node.parentElement) if (node.hidden) return { width: 0, height: 0 };
        return { width: 100, height: 30 };
    }
    scrollIntoView() {}
    click() { this.clicks++; this.onClick?.(); }
}

function fixture(provider) {
    const [href, prefix, meta] = policies[provider];
    const body = new FixtureElement('body');
    const account = body.append(new FixtureElement('span', '', { 'aria-label': `${prefix} Alice Fixture` }));
    const location = { href };
    const context = {
        location,
        document: { body, querySelectorAll: selector => body.querySelectorAll(selector === 'body *' ? '*' : selector), getElementById: () => null },
        getComputedStyle: element => ({ visibility: element.hidden ? 'hidden' : 'visible', opacity: '1' }),
    };
    return { body, location, account, context, prefix, meta };
}
const read = state => JSON.parse(render(snapshot, state));
function readExportList(state, provider) {
    const expected = [provider === 'Facebook' ? 'messenger' : provider.toLowerCase(), provider, 'Alice Fixture', state.prefix];
    const script = `(function(){${exportList} return JSON.stringify(capture(${expected.map(value => JSON.stringify(value)).join(',')}));})()`;
    return JSON.parse(runInNewContext(script, state.context, { timeout: 1000 }));
}
function action(state, page, control, evidence = {}) {
    return render(click, state, {
        url: page.url, account: page.account, prefix: state.prefix, ...control,
        requireActivityDialog: state.meta && page.dialog_open && control.label === 'Create export',
        lines: [], dates: [], allowSubmit: false, ...evidence,
    });
}
const button = label => new FixtureElement('button', label);
const dialog = heading => new FixtureElement('section', heading, { role: 'dialog', 'aria-modal': 'true' });
const activity = () => dialog('Export your information\nCurrent activity');
const facebookReview = 'Confirm your export\nAlice Fixture\nFacebook\nExport to Device · Once\nFormat\nJSON\nDate range\nAll time\nCustomize information\nFriends';

for (const provider of Object.keys(policies)) {
    const label = provider === 'LinkedIn' ? 'Request archive' : 'Create export';
    test(`${provider} waits for the same-document control and rejects stale context`, () => {
        const state = fixture(provider);
        const pending = read(state);
        assert.equal(pending.controls.length, 0);
        const control = state.body.append(button(label));
        const ready = read(state);
        assert.equal(ready.controls.length, 1);
        const [expected] = ready.controls;
        const original = state.location.href;
        state.location.href = 'https://example.invalid/not-the-provider';
        assert.equal(action(state, ready, expected), false);
        state.location.href = original;
        state.account.attributes['aria-label'] = `${state.prefix} Bob Fixture`;
        assert.equal(action(state, ready, expected), false);
        state.account.attributes['aria-label'] = ready.account;
        const duplicate = state.body.append(button(label));
        assert.equal(action(state, ready, expected), false);
        assert.equal(control.clicks + duplicate.clicks, 0);
        duplicate.hidden = true;
        assert.equal(action(state, read(state), expected), true);
        assert.equal(control.clicks, 1);
    });
}

test('Facebook scopes late Create export to the active activity dialog', () => {
    const state = fixture('Facebook');
    const background = state.body.append(button('Create export'));
    const panel = state.body.append(activity());
    assert.deepEqual(read(state).controls, []);
    const actual = panel.append(button('Create export'));
    const observed = read(state);
    assert.equal(observed.facebook_export_activity, true);
    assert.equal(observed.controls.length, 1);
    const blocker = state.body.append(dialog('Security check required'));
    blocker.append(new FixtureElement('input', '', { autocomplete: 'one-time-code' }));
    assert.equal(action(state, observed, observed.controls[0]), false);
    assert.equal(background.clicks + actual.clicks, 0);
    blocker.hidden = true;
    assert.equal(action(state, read(state), observed.controls[0]), true);
    assert.equal(actual.clicks, 1);
    assert.equal(background.clicks, 0);
});

function readyMetaCard(state, provider, category, name = 'Alice Fixture') {
    const panel = provider === 'Facebook' ? state.body.append(activity()) : state.body;
    if (provider !== 'Facebook') panel.append(new FixtureElement('h1', 'Export your information'));
    panel.append(button('Create export'));
    const listing = panel.append(new FixtureElement('section'));
    listing.append(new FixtureElement('h2', 'Available downloads'));
    const card = listing.append(new FixtureElement('article'));
    card.append(new FixtureElement('span', `${name} (${provider})`));
    card.append(new FixtureElement('p', category));
    card.append(new FixtureElement('p', 'Export to Device · Once · JSON'));
    card.append(new FixtureElement('p', 'Expires 12/30/26 · Less than 1 MB'));
    card.append(button('Download'));
    card.append(button('Cancel'));
}

test('Facebook captures the displayed Friends archive and its exact Download control', () => {
    const state = fixture('Facebook');
    state.body.append(button('Download'));
    readyMetaCard(state, 'Facebook', 'Friends');
    const observed = readExportList(state, 'Facebook');
    assert.equal(observed.issue, '');
    assert.equal(observed.page.facebook_export_activity, true);
    assert.equal(observed.cards.length, 1);
    assert.equal(observed.cards[0].section, 'Available downloads');
    const controls = observed.page.controls.filter(control => observed.cards[0].control_indices.includes(control.i));
    assert.deepEqual(controls.map(control => control.label), ['Download', 'Cancel']);
    assert.deepEqual(observed.page.controls.filter(control => control.label === 'Download'), [controls[0]]);
});

test('Instagram captures the Followers and following export and its exact Download control', () => {
    const state = fixture('Instagram');
    readyMetaCard(state, 'Instagram', 'Followers and following');
    const observed = readExportList(state, 'Instagram');
    assert.equal(observed.issue, '');
    assert.equal(observed.cards.length, 1);
    assert.equal(observed.cards[0].section, 'Available downloads');
    const controls = observed.page.controls.filter(control => observed.cards[0].control_indices.includes(control.i));
    assert.deepEqual(controls.map(control => control.label), ['Download', 'Cancel']);
});

test('Meta does not classify a wrong account, unsupported category, or Instagram Friends as ready', () => {
    for (const [provider, category, name, issue] of [
        ['Facebook', 'Friends', 'Bob Fixture', 'changed_account'],
        ['Facebook', 'Messages', 'Alice Fixture', 'unrecognized_export'],
        ['Instagram', 'Friends', 'Alice Fixture', 'unrecognized_export'],
    ]) {
        const state = fixture(provider);
        readyMetaCard(state, provider, category, name);
        const observed = readExportList(state, provider);
        assert.equal(observed.issue, issue);
        assert.equal(observed.cards.length, 0);
    }
});

test('Facebook detects the new chooser and limits activation to one linked Facebook row', () => {
    const state = fixture('Facebook');
    const panel = state.body.append(activity());
    const create = panel.append(button('Create export'));
    const chooser = dialog('Choose a profile\nSelect a profile to export your information');
    create.onClick = () => state.body.append(chooser);
    const activityPage = read(state);
    assert.equal(action(state, activityPage, activityPage.controls[0]), true);
    const sameNameOtherNetwork = chooser.append(button('Alice Fixture\nWhatsApp'));
    const waiting = read(state);
    assert.equal(waiting.facebook_profile_chooser, true);
    assert.equal(waiting.controls.some(control => control.profile_choice?.[1] === 'Facebook'), false);
    const linked = chooser.append(button('Alice Fixture\nFacebook'));
    const exact = read(state);
    const control = exact.controls.find(control => control.profile_choice?.[1] === 'Facebook');
    assert.deepEqual(control.profile_choice, ['Alice Fixture', 'Facebook']);
    const evidence = { profileChoice: control.profile_choice };
    const duplicate = chooser.append(button('Alice Fixture\nFacebook'));
    assert.equal(action(state, exact, control, evidence), false);
    duplicate.hidden = true;
    assert.equal(action(state, exact, control, evidence), true);
    assert.equal(linked.clicks, 1);
    assert.equal(sameNameOtherNetwork.clicks + duplicate.clicks, 0);
});

test('Facebook final activation requires the original review and never handles a provider password', () => {
    const state = fixture('Facebook');
    const review = state.body.append(dialog(facebookReview));
    const submit = review.append(button('Start export'));
    const page = read(state);
    const [expected] = page.controls;
    const evidence = { body: page.text, allowSubmit: true, lines: ['Confirm your export', 'JSON', 'All time', 'Friends'] };
    review.text = facebookReview.replace('JSON', 'HTML');
    assert.equal(action(state, page, expected, evidence), false);
    review.text = facebookReview;
    const prompt = state.body.append(dialog('Confirm your password'));
    const password = prompt.append(new FixtureElement('input', '', { type: 'password' }));
    assert.equal(action(state, page, expected, evidence), false);
    assert.equal(password.value, '');
    assert.equal(submit.clicks, 0);
    prompt.hidden = true;
    submit.onClick = () => { review.hidden = true; state.body.append(activity()); };
    assert.equal(action(state, page, expected, evidence), true);
    assert.equal(action(state, page, expected, evidence), false);
    assert.equal(submit.clicks, 1);
});

test('LinkedIn exact page wrapper rejects changes to selected larger archive', () => {
    const state = fixture('LinkedIn');
    state.body.text = 'Get a copy of your data';
    const selected = state.body.append(new FixtureElement('input', '', {
        type: 'radio', checked: true, 'aria-label': 'Download larger data archive',
    }));
    const request = state.body.append(button('Request archive'));
    const page = read(state);
    const [required, control] = page.controls;
    // The Kotlin adapter compares exact document text, then adds mandatory no-dialog and selected-control checks.
    assert.match(linkedInKotlin, /requireNoDialog = true, requiredControl = requiredControl/);
    assert.match(linkedInKotlin, /innerText:''\)\.slice\(0,20000\)!==/);
    const options = { body: page.text, requireNoDialog: true, allowSubmit: true, required };
    selected.checked = false;
    assert.equal(action(state, page, control, options), false);
    selected.checked = true;
    state.body.text = 'Get a copy of your data\nRequest pending';
    assert.equal(action(state, page, control, options), false);
    state.body.text = 'Get a copy of your data';
    assert.equal(action(state, page, control, options), true);
    assert.equal(request.clicks, 1);
});

function scanFiles(state) {
    return JSON.parse(runInNewContext(`${partsScan}\nJSON.stringify(scan('Alice Fixture', 'Account:'))`,
        state.context, { timeout: 1000 }));
}

function fileRow(panel, ordinal, control = button('Download'), size = '2.2 MB') {
    const row = panel.append(new FixtureElement('div', `Alice Fixture\nFile ${ordinal}\n${size}`));
    row.append(control);
    return control;
}

test('Facebook verifies the single download whose displayed size is Less than 1 MB', () => {
    const state = fixture('Facebook');
    state.body.append(button('Download'));
    const panel = state.body.append(dialog(''));
    panel.append(new FixtureElement('h2', 'Download your files'));
    const download = fileRow(panel, '1 of 1', button('Download'), 'Less than 1 MB');
    const observed = scanFiles(state);
    assert.equal(observed.state, 'Verified');
    assert.equal(observed.controls, 1);
    assert.deepEqual(observed.page.parts, [{
        index: 1, total: 1, size_label: 'Less than 1 MB',
        control: { i: 1, role: 'button', label: 'Download', checked: null, disabled: false },
    }]);
    download.parentElement.text = 'Alice Fixture\nFile 1 of 1\nLess than 1 MB remaining';
    assert.deepEqual(scanFiles(state), { state: 'Unmatched', controls: 1 });
});

test('Facebook multipart observation separates late rows from a disabled next file and ignores controls behind the dialog', () => {
    const state = fixture('Facebook');
    state.body.append(button('Download'));
    assert.deepEqual(scanFiles(state), { state: 'Absent', controls: 0 });
    const panel = state.body.append(dialog(''));
    panel.append(new FixtureElement('h2', 'Download your files'));
    assert.deepEqual(scanFiles(state), { state: 'Incomplete', controls: 0 });
    const first = fileRow(panel, '1 of 2', new FixtureElement('button', 'Download', { 'aria-disabled': 'true' }));
    assert.deepEqual(scanFiles(state), { state: 'Incomplete', controls: 1 });
    fileRow(panel, '2 of 2');
    const disabled = scanFiles(state);
    assert.equal(disabled.state, 'Verified');
    assert.equal(disabled.controls, 2);
    assert.deepEqual(disabled.page.parts.map(part => [part.index, part.control.disabled]), [[1, true], [2, false]]);
    delete first.attributes['aria-disabled'];
    const enabled = scanFiles(state);
    assert.deepEqual(enabled.page.parts.map(part => [part.index, part.control.disabled]), [[1, false], [2, false]]);
    assert.deepEqual(enabled.page.parts.map(part => part.size_label), disabled.page.parts.map(part => part.size_label));
    assert.equal(first.clicks, 0);
});

test('Facebook multipart observation rejects ambiguous or changed file evidence', () => {
    const state = fixture('Facebook');
    const panel = state.body.append(dialog(''));
    panel.append(new FixtureElement('h2', 'Download your files'));
    fileRow(panel, '1 of 2');
    const second = fileRow(panel, '1 of 2');
    assert.deepEqual(scanFiles(state), { state: 'Unmatched', controls: 2 });
    second.parentElement.text = 'Bob Fixture\nFile 2 of 2\n2.2 MB';
    assert.deepEqual(scanFiles(state), { state: 'Unmatched', controls: 2 });
    second.parentElement.text = 'Alice Fixture\nFile 2 of 3\n2.2 MB';
    assert.deepEqual(scanFiles(state), { state: 'Unmatched', controls: 2 });
});

test('Facebook verifies eight mixed-size files while the second download is temporarily disabled', () => {
    const state = fixture('Facebook');
    const panel = state.body.append(dialog(''));
    panel.append(new FixtureElement('h2', 'Download your files'));
    const sizes = ['391 MB', '2.21 GB', '2.53 GB', '2.16 GB', '2.49 GB', '2.36 GB', '2.48 GB', '912 MB'];
    const controls = sizes.map((size, index) => fileRow(panel, `${index + 1} of 8`, button('Download'), size));
    controls[1].attributes['aria-disabled'] = 'true';
    const blocked = scanFiles(state);
    assert.equal(blocked.state, 'Verified');
    assert.equal(blocked.controls, 8);
    assert.deepEqual(blocked.page.parts.map(part => part.size_label), sizes);
    assert.deepEqual(blocked.page.parts.filter(part => part.control.disabled).map(part => part.index), [2]);
    delete controls[1].attributes['aria-disabled'];
    const available = scanFiles(state);
    assert.deepEqual(available.page.parts.map(part => part.index), [1, 2, 3, 4, 5, 6, 7, 8]);
    assert.deepEqual(available.page.parts.map(part => part.size_label), sizes);
    assert.ok(available.page.parts.every(part => !part.control.disabled));
    assert.ok(controls.every(control => control.clicks === 0));
});
