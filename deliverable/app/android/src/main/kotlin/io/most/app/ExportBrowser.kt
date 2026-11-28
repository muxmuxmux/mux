package io.most.app

import java.net.URI
import io.most.shared.PageControl
import io.most.shared.PageSnapshot
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** A provider's reviewed browser destinations and the template's confirmation evidence. */
internal class ExportBrowserPolicy(
    private val destinations: Set<String>,
    private val setupHost: String,
    private val setupPath: Regex,
    val accountLabelPrefix: String,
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
    private val controls = """
var sel='button,a[href],input[type=checkbox],input[type=radio],select,[role=button],[role=checkbox],[role=radio],[role=option],[role=combobox],[role=listbox],[role=menuitemradio],[role=link]';
var els=Array.from(document.querySelectorAll(sel)).filter(function(e){var r=e.getBoundingClientRect();return r.width>0&&r.height>0;});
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
"""
    fun accountScript(policy: ExportBrowserPolicy): String =
        "(function(){try{$controls return account(${JsonPrimitive(policy.accountLabelPrefix)});}catch(e){return '';}})()"

    fun snapshotScript(policy: ExportBrowserPolicy): String = """(function(){try{$controls
return JSON.stringify({url:location.href,account:account(${JsonPrimitive(policy.accountLabelPrefix)}),text:(document.body?document.body.innerText:'').slice(0,20000),controls:els.map(describe)});
}catch(e){return '{}';}})()"""

    fun clickScript(
        policy: ExportBrowserPolicy,
        page: PageSnapshot,
        expected: PageControl,
        requiredLines: Set<String> = emptySet(),
        allowSubmit: Boolean = true,
    ): String {
        val check = buildJsonObject {
            put("url", page.url)
            put("account", page.account)
            put("prefix", policy.accountLabelPrefix)
            put("i", expected.i)
            put("role", expected.role)
            put("label", expected.label)
            expected.checked?.let { put("checked", it) }
            put("lines", JsonArray(requiredLines.map(::JsonPrimitive)))
            put("allowSubmit", allowSubmit)
        }
        return """(function(){try{$controls
var want=$check,e=els[want.i];if(!e||location.href!==want.url||account(want.prefix)!==want.account)return false;
if(!want.allowSubmit&&e.form&&(e.type==='submit'||e.type==='image'))return false;
if(want.lines.length){
var lines=(document.body?document.body.innerText:'').split(/\r?\n/).map(function(s){return s.replace(/\s+/g,' ').trim();});
if(!want.lines.every(function(line){return lines.includes(line);}))return false;}
var actual=describe(e,want.i);
if(actual.role!==want.role||actual.label!==want.label||actual.checked!==(want.checked??null)||actual.disabled)return false;
if(els.filter(function(c,i){var d=describe(c,i);return !d.disabled&&d.role===actual.role&&d.label===actual.label;}).length!==1)return false;
e.scrollIntoView({block:'center'});e.click();return true;
}catch(e){return false;}})()"""
    }
}
