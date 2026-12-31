package io.most.app

import java.net.URI
import io.most.shared.PageControl
import io.most.shared.PageDateInput
import io.most.shared.PageSnapshot
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/** A provider's reviewed browser destinations and the template's confirmation evidence. */
internal class ExportBrowserPolicy(
    private val destinations: Set<String>,
    private val setupHost: String,
    private val setupPath: Regex,
    val accountLabelPrefix: String,
    val inspectFacebookProfileChooser: Boolean = false,
) {
    fun allows(url: String): Boolean = secureHost(url)?.let { it in destinations } == true

    fun acceptsSetup(url: String): Boolean =
        secureHost(url) == setupHost && setupPath.matches(URI(url).path.orEmpty())

    private fun secureHost(url: String): String? = runCatching {
        val u = URI(url)
        u.host?.lowercase()?.takeIf { u.scheme == "https" && u.rawUserInfo == null && u.port in setOf(-1, 443) }
    }.getOrNull()
}

/** The setup driver observes accessible controls and regenerates their identity before a click. */
internal object ExportBrowser {
    internal val securityPromptScript = """
function securityPrompt(){return Array.from(document.querySelectorAll('input[type=password],input[autocomplete=one-time-code]')).some(visible);}
"""

    private val controls = """
var sel='button,a[href],input[type=checkbox],input[type=radio],select,[role=button],[role=checkbox],[role=radio],[role=option],[role=combobox],[role=listbox],[role=menuitemradio],[role=link]';
function visible(e){
if(e.closest('[inert],[aria-hidden=true]'))return false;
var r=e.getBoundingClientRect();
if(!r.width||!r.height)return false;
for(var p=e;p;p=p.parentElement){var style=getComputedStyle(p);
if(style.visibility!=='visible'||Number(style.opacity)===0||style.contentVisibility==='hidden')return false;}
return true;
}
var els=Array.from(document.querySelectorAll(sel)).filter(function(e){var r=e.getBoundingClientRect();return r.width>0&&r.height>0;});
$securityPromptScript
function name(e){var l=e.getAttribute('aria-label');if(l)return l;var by=e.getAttribute('aria-labelledby');
if(by){var t=by.split(' ').map(function(id){var x=document.getElementById(id);return x?x.innerText:'';}).join(' ');if(t.trim())return t;}
if(e.id){var lab=Array.from(e.labels||[])[0];if(lab)return lab.innerText;}
var p=e.closest('label');if(p)return p.innerText;return e.innerText||e.value||'';}
function role(e){var r=e.getAttribute('role');if(r)return r;var t=e.tagName.toLowerCase();if(t=='a')return 'link';if(t=='select')return 'select';if(t=='input')return e.type;return t;}
function state(e){var a=e.getAttribute('aria-checked')||e.getAttribute('aria-selected');if(a==='true')return true;if(a==='false')return false;
if(e.type=='checkbox'||e.type=='radio')return e.checked;return null;}

function describe(e,i){var n=(name(e)||'');if(role(e)=='combobox'&&e.innerText&&n.indexOf(e.innerText)<0)n=n+' '+e.innerText;
return {i:i,role:role(e),label:n.replace(/\s+/g,' ').trim().slice(0,160),checked:state(e),disabled:e.disabled===true||e.getAttribute('aria-disabled')==='true'};}
function account(prefix){var candidates=Array.from(document.querySelectorAll('[aria-label]')).filter(function(e){
var r=e.getBoundingClientRect(),label=e.getAttribute('aria-label')||'';
return r.width>0&&r.height>0&&label.trim().toLowerCase().startsWith(prefix.toLowerCase());});
return candidates.length===1?(candidates[0].getAttribute('aria-label')||''):'';}
function dialogOpen(){return Array.from(document.querySelectorAll('dialog[open],[role=dialog],[aria-modal=true]')).some(function(e){
var r=e.getBoundingClientRect();return r.width>0&&r.height>0&&getComputedStyle(e).visibility==='visible'&&!e.closest('[aria-hidden=true]');});}
function dateLabel(e){return (name(e)||'').replace(/\s+/g,' ').trim();}
function dateInputs(){return Array.from(document.querySelectorAll('input[type=date],input[type=text],input:not([type])')).filter(function(e){
var r=e.getBoundingClientRect(),label=dateLabel(e);return (label==='Start date'||label==='End date')&&
    r.width>0&&r.height>0&&getComputedStyle(e).visibility==='visible'&&
    !e.disabled&&!e.readOnly&&!e.closest('[inert],[aria-hidden=true]');});}
function describeDate(e,i){return {i:i,label:dateLabel(e),value:e.value,type:e.type};}
function findDate(w){var list=dateInputs(),e=list[w.i];if(!e)return null;var a=describeDate(e,w.i);
return a.type===w.type&&a.label===w.label&&a.value===w.value&&list.filter(function(x){return dateLabel(x)===w.label;}).length===1?e:null;}
"""
    internal val facebookProfileChooserScript = """
function profileChoiceLines(e){return (e.innerText||'').split(/\r?\n/).map(function(s){return s.replace(/[\s\u00a0]+/g,' ').trim();}).filter(Boolean);}
function facebookDialogs(){
return Array.from(document.querySelectorAll('dialog[open],[role=dialog],[aria-modal=true]')).filter(visible).filter(function(e,i,all){
return !all.some(function(other){return other!==e&&e.contains(other);});});
}
function facebookChooserHeadings(e){
if(!e)return false;
var lines=profileChoiceLines(e);
return lines.includes('Choose a profile')&&lines.some(function(s){return s==='Select a profile to export your information'||s==='Select a profile to export your information.';});
}
function facebookProfileChooser(){
var dialogs=facebookDialogs();
var matching=dialogs.filter(facebookChooserHeadings);
var selected=matching.length===1?matching[0]:null;
var active=selected&&!securityPrompt()&&dialogs.every(function(e){return e===selected||facebookActivityPanel(e);});
return {open:matching.length>0||facebookChooserHeadings(document.body),dialog:active?selected:null};
}
function facebookActivityPanel(dialog){
var lines=profileChoiceLines(dialog);
var forms=['Choose a profile','Choose where to export','Confirm your export','Choose specific info to export','Format','Date range',
    'Confirm your password','Security check','Security check required','Download your files'];
var activity=['Current activity','Past activity','Available downloads','Requested','No exports','No exports available','No downloads available'];
return lines.filter(function(s){return s==='Export your information';}).length===1&&
    activity.some(function(s){return lines.includes(s);})&&!forms.some(function(s){return lines.includes(s);});
}
function facebookActivityDialog(){
var dialogs=facebookDialogs();
if(dialogs.length!==1||securityPrompt()||facebookProfileChooser().open)return null;
return facebookActivityPanel(dialogs[0])?dialogs[0]:null;
}
function facebookFormDialog(){
var dialogs=facebookDialogs(),forms=dialogs.filter(function(e){var lines=profileChoiceLines(e);
var step=['Choose a profile','Choose where to export','Confirm your export','Choose specific info to export','Format','Date range'];
return step.some(function(heading){return lines.includes(heading);});});
return forms.length===1&&!securityPrompt()&&dialogs.every(function(e){return e===forms[0]||facebookActivityPanel(e);})?forms[0]:null;
}
function facebookFormText(dialog){
return (dialog?dialog.innerText:document.body?document.body.innerText:'').slice(0,20000);
}
function profileParts(row){
var lines=profileChoiceLines(row);
if(lines.length===2)return lines;
if(lines.length!==1)return null;
var facebook=Array.from(row.querySelectorAll('span,div')).filter(function(e){
return visible(e)&&profileChoiceLines(e).join(' ')==='Facebook';});
if(facebook.length&&lines[0].endsWith(' Facebook'))return [lines[0].slice(0,-9).trim(),'Facebook'];
var marker=Array.from(row.querySelectorAll('img,[role=img]')).some(function(e){
return visible(e)&&(e.getAttribute('alt')==='Facebook'||e.getAttribute('aria-label')==='Facebook');});
return marker?[lines[0],'Facebook']:null;
}
function profileControl(e){
return ['button','link'].includes(role(e))&&visible(e);
}
function profileChoice(e,dialog){
if(!dialog||!dialog.contains(e)||!profileControl(e))return null;
for(var row=e,depth=0;row&&row!==dialog&&depth<4;row=row.parentElement,depth++){
if(els.filter(function(c){return row.contains(c)&&profileControl(c);}).length!==1)return null;
var lines=profileParts(row);
if(lines&&lines.every(function(s){return s.length>0&&s.length<=160;}))return lines;
}
return null;
}
function sameProfileChoice(e,dialog,want){
var lines=profileChoice(e,dialog);
return !!lines&&lines[0]===want[0]&&lines[1]===want[1];
}
"""

    fun accountScript(policy: ExportBrowserPolicy): String =
        "(function(){try{$controls return account(${JsonPrimitive(policy.accountLabelPrefix)});}catch(e){return '';}})()"

    fun snapshotScript(policy: ExportBrowserPolicy): String = """(function(){try{$controls
${if (policy.inspectFacebookProfileChooser) facebookProfileChooserScript else ""}
var chooser=${if (policy.inspectFacebookProfileChooser) "facebookProfileChooser()" else "{open:false,dialog:null}"};
var activity=${if (policy.inspectFacebookProfileChooser) "facebookActivityDialog()" else "null"};
var form=${if (policy.inspectFacebookProfileChooser) "chooser.dialog||facebookFormDialog()||activity" else "null"};
var described=els.map(function(e,i){
if(form&&(!form.contains(e)||!visible(e)))return null;
var c=describe(e,i);
if(chooser.dialog){var choice=profileChoice(e,chooser.dialog);if(choice)c.profile_choice=choice;}
return c;}).filter(Boolean);
return JSON.stringify({url:location.href,account:account(${JsonPrimitive(policy.accountLabelPrefix)}),text:${if (policy.inspectFacebookProfileChooser) "facebookFormText(form)" else "(document.body?document.body.innerText:'').slice(0,20000)"},controls:described,dialog_open:dialogOpen(),date_inputs:dateInputs().map(describeDate),facebook_profile_chooser:chooser.open,facebook_export_activity:!!activity});
}catch(e){return '{}';}})()"""

    /** Observe the provider's actual click before navigation removes the ready card. */
    fun manualArchiveGestureScript(policy: ExportBrowserPolicy, label: String, token: String): String =
        """(function(){try{
var token=${JsonPrimitive(token)};
if(window.__muxArchiveGestureToken===token)return true;
window.__muxArchiveGestureToken=token;
document.addEventListener('click',function(event){
if(!event.isTrusted||!(event.target instanceof Element))return;
var button=event.target.closest('button,a[href],[role=button],[role=link]');if(!button)return;
(function(){$controls
var index=els.indexOf(button);if(index<0)return;
var control=describe(button,index);
if(control.disabled||control.label!==${JsonPrimitive(label)}||!['button','link'].includes(control.role)||
  getComputedStyle(button).visibility!=='visible'||button.closest('[inert],[aria-hidden=true]'))return;
var evidence={url:location.href,account:account(${JsonPrimitive(policy.accountLabelPrefix)}),
text:(document.body?document.body.innerText:'').slice(0,20000),controls:els.map(describe),dialog_open:dialogOpen(),date_inputs:[]};
window.prompt(token,JSON.stringify(evidence));
})();
},true);
return true;
}catch(e){return false;}})()"""

    fun clickScript(
        policy: ExportBrowserPolicy,
        page: PageSnapshot,
        expected: PageControl,
        requiredLines: Set<String> = emptySet(),
        allowSubmit: Boolean = true,
        requireNoDialog: Boolean = false,
        requiredControl: PageControl? = null,
        exactPage: Boolean = false,
        requiredDates: List<PageDateInput> = emptyList(),
        requiredChoices: List<PageControl>? = null,
    ): String {
        if (expected.profileChoice != null &&
            (!policy.inspectFacebookProfileChooser || !policy.acceptsSetup(page.url) || allowSubmit)) return "false"
        val check = buildJsonObject {
            put("url", page.url)
            put("account", page.account)
            put("prefix", policy.accountLabelPrefix)
            put("i", expected.i)
            put("role", expected.role)
            put("label", expected.label)
            expected.profileChoice?.let { put("profileChoice", JsonArray(it.map(::JsonPrimitive))) }
            expected.checked?.let { put("checked", it) }
            put("lines", JsonArray(requiredLines.map(::JsonPrimitive)))
            put("allowSubmit", allowSubmit)
            put("requireNoDialog", requireNoDialog)
            put("requireActivityDialog", policy.inspectFacebookProfileChooser && page.dialogOpen && expected.label == "Create export")
            if (exactPage) put("body", page.text)
            put("dates", JsonArray(requiredDates.map { dateEvidence(it) }))
            requiredChoices?.let { controls -> put("choices", JsonArray(controls.map { control ->
                buildJsonObject {
                    put("i", control.i)
                    put("label", control.label)
                    put("disabled", control.disabled)
                    control.checked?.let { put("checked", it) }
                }
            })) }
            requiredControl?.let {
                putJsonObject("required") {
                    put("i", it.i)
                    put("role", it.role)
                    put("label", it.label)
                    it.checked?.let { checked -> put("checked", checked) }
                }
            }
        }
        return """(function(){try{$controls
${if (policy.inspectFacebookProfileChooser) facebookProfileChooserScript else ""}
var want=$check,e=els[want.i];if(!e||location.href!==want.url||account(want.prefix)!==want.account)return false;
var activity=${if (policy.inspectFacebookProfileChooser) "facebookActivityDialog()" else "null"};
var chooser=${if (policy.inspectFacebookProfileChooser) "facebookProfileChooser()" else "{open:false,dialog:null}"};
var form=${if (policy.inspectFacebookProfileChooser) "chooser.dialog||facebookFormDialog()||activity" else "null"};
if(want.requireActivityDialog&&!activity)return false;
if(chooser.open&&!want.profileChoice)return false;
if(securityPrompt()||!visible(e)||form&&!form.contains(e))return false;
var text=${if (policy.inspectFacebookProfileChooser) "facebookFormText(form)" else "(document.body?document.body.innerText:'').slice(0,20000)"};
if(want.body!==undefined&&text!==want.body)return false;
if(!want.allowSubmit&&e.form&&(e.type==='submit'||e.type==='image'))return false;
if(want.requireNoDialog&&(dialogOpen()||getComputedStyle(e).visibility!=='visible'||e.closest('[inert],[aria-hidden=true]')))return false;
if(want.lines.length){
var lines=text.split(/\r?\n/).map(function(s){return s.replace(/[\s\u00a0]+/g,' ').trim();});
if(!want.lines.every(function(line){return lines.includes(line);}))return false;}
var actual=describe(e,want.i);
if(actual.role!==want.role||actual.label!==want.label||actual.checked!==(want.checked??null)||actual.disabled)return false;
if(want.required){
var w=want.required,r=els[w.i];if(!r||form&&(!form.contains(r)||!visible(r)))return false;r=describe(r,w.i);
if(r.disabled||r.role!==w.role||r.label!==w.label||r.checked!==(w.checked??null))return false;}
if(want.choices){
var current=els.map(function(c,i){return (!form||form.contains(c)&&visible(c))?describe(c,i):null;})
.filter(function(c){return c&&c.role==='checkbox';});
if(current.length!==want.choices.length||!current.every(function(c,i){var w=want.choices[i];
return c.i===w.i&&c.label===w.label&&c.checked===w.checked&&c.disabled===w.disabled;}))return false;}
if(!want.dates.every(function(date){return !!findDate(date);}))return false;
if(want.profileChoice){
var dialog=chooser.dialog;
if(!sameProfileChoice(e,dialog,want.profileChoice)||els.filter(function(c){var choice=profileChoice(c,dialog);
return choice&&choice[1]==='Facebook';}).length!==1)return false;
}else if(els.filter(function(c,i){if(form&&(!form.contains(c)||!visible(c)))return false;var d=describe(c,i);
return !d.disabled&&(want.requireNoDialog?['button','link'].includes(d.role):d.role===actual.role)&&d.label===actual.label;}).length!==1)return false;
e.scrollIntoView({block:'center'});e.click();return true;
}catch(e){return false;}})()"""
    }

    private fun dateEvidence(input: PageDateInput, replacement: String? = null) = buildJsonObject {
        put("i", input.i)
        put("label", input.label)
        put("value", input.value)
        put("type", input.type)
        replacement?.let { put("replacement", it) }
    }

    fun setMetaDateRangeScript(policy: ExportBrowserPolicy, page: PageSnapshot, step: GuidedExportStep.SetDates): String {
        val startValue = step.range.startValue(step.start) ?: return "false"
        val endValue = step.range.endValue(step.end) ?: return "false"
        val expected = buildJsonObject {
            put("url", page.url)
            put("prefix", policy.accountLabelPrefix)
            put("account", page.account)
            put("lines", JsonArray(step.requiredLines.map(::JsonPrimitive)))
            put("start", dateEvidence(step.start, startValue))
            put("end", dateEvidence(step.end, endValue))
        }
        return """(function(){try{$controls
var want=$expected;
if(location.href!==want.url||account(want.prefix)!==want.account)return false;
var lines=(document.body?document.body.innerText:'').split(/\r?\n/).map(function(s){return s.replace(/\s+/g,' ').trim();});
if(!want.lines.every(function(line){return lines.includes(line);}))return false;
if(!findDate(want.start)||!findDate(want.end)||want.start.i===want.end.i)return false;
var setter=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set;
function fill(w){var e=findDate(w);if(!e)return false;if(e.value===w.replacement)return true;
setter.call(e,w.replacement);if(e.value!==w.replacement)return false;
e.dispatchEvent(new Event('input',{bubbles:true}));e.dispatchEvent(new Event('change',{bubbles:true}));return true;}
return fill(want.start)&&fill(want.end);
}catch(e){return false;}})()"""
    }
}
