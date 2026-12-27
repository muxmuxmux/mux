import { finderCapture, finderPage, readFinderSelection } from "./capture.mjs";

const status = document.getElementById("status");
const preview = document.getElementById("selection");
const copy = document.getElementById("copy");

async function captureActiveTab() {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    const page = finderPage(tab?.url);
    if (!page || tab.id === undefined) {
        status.textContent = "Open the Google Find Hub or Apple Find Devices dashboard in this tab.";
        return;
    }
    const [result] = await chrome.scripting.executeScript({
        target: { tabId: tab.id },
        func: readFinderSelection,
        args: [page.origin, page.path],
    });
    const capture = finderCapture(page.provider, result?.result);
    if (!capture) {
        status.textContent = "Select the visible name and status of one device, then open this extension again.";
        return;
    }
    status.textContent = "Review the selected device details before copying.";
    preview.textContent = result.result;
    preview.hidden = false;
    copy.hidden = false;
    copy.addEventListener("click", async () => {
        try {
            await navigator.clipboard.writeText(capture);
            status.textContent = "Copied. In Mux, open the device's account and paste the capture when saving the device.";
        } catch {
            status.textContent = "Chrome couldn't copy the capture. Try copying again or enter the details in Mux.";
        }
    });
}

captureActiveTab().catch(() => {
    status.textContent = "Couldn't read the selection. Return to the dashboard, select a device's details and try again.";
});
