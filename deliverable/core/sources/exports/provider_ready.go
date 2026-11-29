package exports

import (
	"regexp"
	"strings"
)

var (
	linkedinReadySubject = regexp.MustCompile(`^(?:(?:a copy of )?your )?(?:linkedin )?(?:data(?: archive)?|archive) (?:is )?ready(?: to download| for download)?$`)
	metaReadySubject     = regexp.MustCompile(`^(?:a copy of )?your (?:(facebook|instagram|meta) )?(?:information|data(?: archive)?|download|export) is ready(?: to (?:download|be downloaded)| for download)?$`)
	metaReadyRequest     = regexp.MustCompile(`^the information you requested for (facebook|instagram) is now available to download\b`)
)

// ProviderReadyNetwork recognizes email metadata for a UI shortcut. The email never provides
// a request, signed URL, provider account ID or archive authorization.
func ProviderReadyNetwork(mail ReadyMail, subject, text string) string {
	if len(subject) > 256 || !mail.Authenticated() || !mail.BoundTo(mail.MailboxAddress) {
		return ""
	}
	subject = strings.TrimRight(strings.Join(strings.Fields(strings.ToLower(subject)), " "), ".!")
	_, domain, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mail.From)), "@")
	switch domain {
	case "linkedin.com", "e.linkedin.com", "el.linkedin.com", "cs.linkedin.com":
		if linkedinReadySubject.MatchString(subject) {
			return "linkedin"
		}
	case "facebookmail.com", "facebook.com", "meta.com", "account.meta.com", "mail.instagram.com", "instagram.com":
		match := metaReadySubject.FindStringSubmatch(subject)
		if match == nil {
			return ""
		}
		service := match[1]
		if service == "" || service == "meta" {
			service = metaReadyService(text)
		}
		switch service {
		case "facebook":
			return "messenger"
		case "instagram":
			return "instagram"
		}
	}
	return ""
}

// Accounts Center can export both services. A shared sender or generic subject is insufficient
// when the heading does not name exactly one of them.
func metaReadyService(text string) string {
	if len(text) > 2048 {
		text = text[:2048]
	}
	var service string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(strings.Join(strings.Fields(strings.ToLower(line)), " "), ".!")
		match := metaReadySubject.FindStringSubmatch(line)
		if match == nil {
			match = metaReadyRequest.FindStringSubmatch(line)
		}
		if match == nil || (match[1] != "facebook" && match[1] != "instagram") {
			continue
		}
		if service != "" && service != match[1] {
			return ""
		}
		service = match[1]
	}
	return service
}
