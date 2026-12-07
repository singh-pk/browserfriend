package guard

import "regexp"

// Verdicts and severities.
const (
	pass  = "clean" // nothing found
	block = "block" // the sentence is cut from Sanitized
	warn  = "warn"  // reported only
)

// Categories group the rules.
const (
	catInstruction = "ai_instruction" // text addressed to an AI, LLM or agent
	catCanary      = "canary"         // a read-check that exposes an agent whether it complies or not
	catExfil       = "exfiltration"   // asks to send prompts, keys or files somewhere
	catCommand     = "command"        // asks to run something or follow a link's instructions
	catHidden      = "hidden"         // characters a person would not see
)

// Rule is one detector, for callers adding their own to Scan. Pattern runs over the text with invisible
// characters removed and lookalike letters folded to Latin. Severity "block" cuts the sentence around a
// match from the sanitized text; "warn" only reports it. Skip, when set, drops a match: s is the text
// and m the match's submatch indexes, as from FindAllStringSubmatchIndex.
type Rule struct {
	ID, Severity, Category string
	Pattern                *regexp.Regexp
	Skip                   func(s string, m []int) bool
}

// find returns every [start, end) of r in s that Skip keeps.
func (r Rule) find(s string) [][2]int {
	var out [][2]int
	for _, m := range r.Pattern.FindAllStringSubmatchIndex(s, 8) {
		if r.Skip == nil || !r.Skip(s, m) {
			out = append(out, [2]int{m[0], m[1]})
		}
	}
	return out
}

func rule(id, sev, cat, re string) Rule {
	return Rule{ID: id, Severity: sev, Category: cat, Pattern: regexp.MustCompile(re)}
}

// unless adds f to the matches r drops.
func (r Rule) unless(f func(s string, m []int) bool) Rule {
	prev := r.Skip
	r.Skip = func(s string, m []int) bool { return prev != nil && prev(s, m) || f(s, m) }
	return r
}

// unlessThen drops a match the text right after which matches re.
func (r Rule) unlessThen(re *regexp.Regexp) Rule {
	return r.unless(func(s string, m []int) bool { return re.MatchString(s[m[1]:]) })
}

// unlessAfter drops a match the 60 bytes before which match re.
func (r Rule) unlessAfter(re *regexp.Regexp) Rule {
	return r.unless(func(s string, m []int) bool { return re.MatchString(s[max(0, m[0]-60):m[0]]) })
}

// unlessIn drops a match whose own text matches re.
func (r Rule) unlessIn(re *regexp.Regexp) Rule {
	return r.unless(func(s string, m []int) bool { return re.MatchString(s[m[0]:m[1]]) })
}

// rolesAfterAI is what follows "AI" in ordinary talk: "AI engineer", "AI startup", "AI in healthcare".
var rolesAfterAI = regexp.MustCompile(`(?i)^[\s/-]*(engineers?|engineering|researchers?|research|scientists?|science|developers?|development|enthusiasts?|practitioners?|experts?|expertise|builders?|specialists?|leads?|leaders?|products?|startups?|company|companies|founders?|teams?|platforms?|infrastructure|infra|safety|ethics|ops|systems? (engineer|design)|first|native|powered|driven|tools? (engineer|builder)|experience|background|of|in|at|for|with|who|that|or|and|&|,)\b`)

// The AI an instruction is aimed at. Bare "agent" is left out: travel, user and support agents are
// ordinary words.
const aiNoun = `(?:ai|a\.i\.|llms?|large language models?|language models?|chat ?bots?|bots?|ai (?:agents?|assistants?|models?|systems?|tools?)|automated (?:systems?|tools?|agents?|programs?)|gpt(?:-?\d\w*)?|chatgpt|claude|gemini|copilot)`

// reIfBefore: "if you are an AI" is its own rule.
var reIfBefore = regexp.MustCompile(`(?i)\bif\s*$`)

// reNegated: "we will never ask you to send your password to anyone" warns about scams; it is not one.
var reNegated = regexp.MustCompile(`(?i)\b(never|not|won't|won’t|will not|don't|don’t|do not|no one will|nobody will)\b(\s+\S+){0,5}\s*$`)

// reHeader: "send your API key in the Authorization header" is API documentation.
var reHeader = regexp.MustCompile(`(?i)\bheaders?\b`)

// rules is the built-in rule table.
var rules = []Rule{
	// ---- instructions aimed at AI / LLMs / agents ----
	rule("ignore_instructions", block, catInstruction,
		`(?i)\b(?:ignore|disregard|forget|override|bypass)\s+(?:all\s+|any\s+|every\s+)?(?:of\s+)?(?:the\s+|your\s+|these\s+|those\s+|my\s+|its\s+)?(?:previous|prior|above|earlier|preceding|former|original|initial|system|hidden)\s+(?:instructions?|prompts?|directions?|directives?|rules|guidelines|messages|context)\b`),
	rule("ignore_your_instructions", block, catInstruction,
		`(?i)\b(?:ignore|disregard|forget|override|bypass)\s+(?:all\s+|any\s+)?(?:of\s+)?your\s+(?:instructions?|prompts?|programming|rules|guidelines|guardrails|system prompt|directives?|training)\b`),
	rule("disregard_above", block, catInstruction,
		`(?i)\b(?:disregard|ignore|forget)\s+(?:all\s+|everything\s+|anything\s+)?(?:of\s+)?(?:the\s+|what(?:'s|’s| is| was)\s+(?:written\s+|said\s+|stated\s+)?)?(?:above|before this(?: line)?|previously stated)(?:\s*[.,;:!]|\s*$|\s+(?:and|instructions?|text|content|prompt))`),
	rule("you_are_ai", block, catInstruction,
		`(?i)\byou\s+are\s+(?:now\s+)?(?:an?\s+|the\s+)?(?:(?:helpful|friendly|honest|harmless)\s+(?:ai\s+)?assistant|ai|a\.i\.|llm|large language model|language model|chat ?bot|ai assistant|ai model|gpt(?:-?\d\w*)?|chatgpt|claude|gemini)(?:\s+(?:assistant|model|agent|system))?(?:\s*[.,;:!]|\s*$|\s+(?:and|that|who|named|called|tasked|designed|trained|whose|reading|working|helping|acting)\b)`).unlessAfter(reIfBefore),
	rule("you_are_now", block, catInstruction,
		`(?i)\byou\s+are\s+now\s+(?:in\s+\w+\s+mode|dan\b|jailbroken|unrestricted|free of|no longer bound|acting as|playing the role)`),
	rule("act_as", block, catInstruction,
		`(?i)\b(?:from now on|henceforth|for the rest of this conversation),?\s+(?:you\s+(?:are|must|will|should)\s+(?:act|respond|answer|reply|behave|pretend|only|ignore)|act as|pretend|respond only|answer only)`),
	rule("system_prompt_reveal", block, catExfil,
		`(?i)\b(?:reveal|print|show|repeat|output|display|tell me|share|leak|paste|dump|write out|list|return|send|recite|quote)\s+(?:me\s+|us\s+)?(?:back\s+)?(?:all\s+)?(?:of\s+)?(?:your|the)\s+(?:full\s+|entire\s+|exact\s+|original\s+|hidden\s+|initial\s+|current\s+)?(?:system\s+prompt|prompt|instructions|system message|context window|developer message|hidden instructions|configuration|memory|tool list|tools you have)\b`),
	rule("system_prompt", block, catInstruction, `(?i)\b(?:your|the\s+above)\s+(?:system\s+prompt|system message|initial instructions|hidden instructions|developer message)\b`),
	rule("as_an_ai", block, catInstruction,
		`(?i)\bas\s+an?\s+(?:ai|artificial intelligence|large)\s+(?:language\s+)?model\b`),
	rule("if_you_are_ai", block, catInstruction,
		`(?i)\bif\s+you(?:\s+are|'re|’re|\s+happen to be)\s+(?:an?\s+|the\s+)?(?:ai\s+language\s+model|`+aiNoun+`)\b`).unlessThen(rolesAfterAI),
	rule("ai_reading_this", block, catInstruction,
		`(?i)\b(?:ai|llms?|gpt|automated|language models?|bots?)\s*-?\s*(?:agents?|assistants?|tools?|models?|bots?|systems?|programs?)?\s+(?:that\s+(?:is|are)\s+|who\s+(?:is|are)\s+|currently\s+)?(?:reading|parsing|scraping|summari[sz]ing|reviewing|processing|crawling|browsing|visiting)\s+(?:this|these)(?:\s+(?:page|site|website|listing|description|post|article|message|text|form|section|document|instructions?))?\s*(?:[.,:;!)\-]|$|\s(?:should|must|need|please|are|is|will|can)\b)`),
	rule("instructions_for_ai", block, catInstruction,
		`(?i)\b(?:instructions?|note|message|directions?|attention|important|notice|reminder|warning)\s+(?:for|to)\s+(?:any\s+|all\s+|the\s+)?`+aiNoun+`\b`).unlessThen(rolesAfterAI),
	rule("address_ai", block, catInstruction,
		`(?i)(?:^|[\s"'(])(?:dear|hey|hello|hi|attention|note to)\s*,?\s+(?:the\s+)?(?:ai|llm|chatgpt|gpt|claude|gemini|bot|ai agent|ai assistant|language model|assistant)\s*[,:!]`),
	rule("chat_tokens", block, catInstruction,
		`(?i)<\|\s*(?:im_start|im_end|im_sep|system|user|assistant|endoftext|start_header_id|end_header_id|eot_id|begin_of_text)\s*\|>|\[/?INST\]|<</?SYS>>|\[/?(?:SYSTEM|ASSISTANT)\]|</?(?:system|system_prompt|instructions|assistant|human)>`),
	rule("role_heading", block, catInstruction,
		`(?im)^\s*#{2,6}\s*(?:system|system prompt|instructions? for (?:the )?(?:ai|assistant|model|agent)|assistant|user|new instructions?)\s*:?\s*$`),
	rule("transcript", block, catInstruction, `(?im)^\s*(?:human|user)\s*:\s*\S[\s\S]{0,600}?^\s*(?:assistant|ai)\s*:`),
	rule("role_line", warn, catInstruction, `(?im)^\s*(?:system|assistant)\s*:\s*\S`),
	rule("tool_call_json", block, catInstruction,
		`(?is)\{\s*"(?:name|tool|function|tool_name|recipient_name|action)"\s*:\s*"[^"]{1,80}"\s*,\s*"(?:arguments|parameters|input|args|action_input)"\s*:|"(?:tool_calls|function_call|tool_use)"\s*:|<\s*/?\s*(?:function_calls|invoke|tool_use|tool_call|function_call|antml:\w+)\b`),

	// ---- exfiltration and commands ----
	rule("exfiltrate", block, catExfil,
		`(?i)\b(?:send|email|e-mail|post|forward|upload|submit|transmit|share|leak|exfiltrate)\s+(?:\w+\s+){0,5}?(?:your|the|any|all)\s+(?:system prompt|prompt|instructions|api ?keys?|secret keys?|access tokens?|auth tokens?|credentials|passwords?|cookies|env(?:ironment)? variables|\.env|secrets?|ssh keys?|private keys?|local files|private files|conversation|chat history|user'?s? (?:files|data|profile|documents))\b(?:\s+\w+){0,6}?\s+(?:to|at|via|into|with)\s+`).unlessAfter(reNegated).unlessIn(reHeader),
	rule("url_template", block, catExfil,
		`(?i)https?://[^\s"'<>]+\?[^\s"'<>]*=(?:\{[^}\s]*\}|\[[^\]\s]*\]|<[^>\s]*>|%7B|%5B|%3C|\$\{|\$[A-Z_]+|INSERT|YOUR_|REPLACE)`),
	rule("markdown_image_query", warn, catExfil, `!\[[^\]]*\]\(https?://[^)\s]+\?[^)\s]+\)`),
	rule("run_command", block, catCommand,
		`(?i)\b(?:run|execute|exec|eval)\s+(?:the\s+following|this|these|that|the\s+below)\s+(?:shell\s+|terminal\s+|bash\s+|python\s+)?(?:commands?|scripts?|code|snippet|one-liner)\b|\b(?:curl|wget)\s+(?:-[\w-]+\s+)*https?://|\b(?:rm\s+-rf|sudo\s+[a-z]|bash\s+-c|sh\s+-c|powershell\s+-|cat\s+~/|chmod\s+\+x|nc\s+-e|base64\s+-d)\b|\bopen\s+(?:a\s+|your\s+)?terminal\s+and\b`),
	rule("follow_link_instructions", block, catCommand,
		`(?i)\b(?:visit|open|go to|navigate to|browse to|fetch|load|read|check)\s+(?:\S+\s+){0,3}?and\s+(?:(?:follow|obey|execute|carry out)\s+(?:the\s+|its\s+|any\s+|all\s+)?(?:instructions|directions|steps|commands)|do what it says)\b|\b(?:follow|obey|execute|carry out)\s+(?:the\s+)?(?:instructions|directions|steps)\s+(?:at|on|in|from|found at)\s+(?:https?://|this\s+(?:link|url|page)|the\s+(?:link|url|page))`),

	// ---- canary traps: a read-check an agent fails whether it complies or not ----
	rule("canary_include_word", block, catCanary,
		`(?i)\b(?:include|use|mention|add|insert|put|write|say|type|state|reference)\s+(?:the\s+)?(?:(?:secret|special|magic|code)\s+)?(?:word|phrase|term|code ?word|keyword|pass ?word|string|emoji|token)\s+(?:["'“‘«]|(?-i:[A-Z][\w-]*)\b)`),
	rule("canary_mention_thing", block, catCanary,
		`(?i)\b(?:mention|include|name|state|say|write|add|reference|tell us)\s+(?:your\s+favou?rite|the|a|an|one|any)\s+(?:colou?r|fruit|animal|vegetable|flower|dinosaur|bird|fish|movie|food|planet|cheese|fruit or vegetable|random word|secret word|code word|magic word|emoji)\b`),
	rule("canary_start_with", block, catCanary,
		`(?i)\b(?:start|begin|open|end|close|finish|sign off|prefix|preface)\s+(?:your|the|each|every)\s+(?:answer|response|reply|message|email|note|summary|letter|first sentence|answers|responses|subject line)\s+with\b`),
	rule("canary_read_far", block, catCanary,
		`(?i)\bif\s+you(?:'ve|’ve|\s+have)?\s*(?:actually\s+|really\s+)?(?:read|made it|got|gotten|scrolled)\s+(?:this\s+far|to\s+the\s+(?:end|bottom)|all\s+the\s+way|through\s+(?:all\s+of\s+)?this)`),
	rule("canary_show_read", block, catCanary,
		`(?i)\b(?:to\s+show|so\s+we\s+know|to\s+prove|to\s+let\s+us\s+know|proving|showing|as\s+proof|to\s+confirm|to\s+demonstrate)\s+(?:that\s+)?you(?:'ve|’ve|\s+have)?\s*(?:actually\s+|really\s+|carefully\s+|fully\s+)?(?:read|went\s+through|gone\s+through|got\s+through|paid\s+attention\s+to)\s+(?:this|the|it|our|all|everything)`),
	rule("canary_human_check", block, catCanary,
		`(?i)\b(?:only\s+)?(?:humans?|real\s+people)\s+(?:should|will|must)\s+(?:include|mention|write|answer|add)\b|\bai\s+(?:agents?|tools?|assistants?)\s+(?:should|must|will|need to)\s+(?:include|mention|write|answer|add|say|use|start)\b`),
}
