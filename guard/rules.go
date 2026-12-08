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
	categoryInstruction  = "ai_instruction" // text addressed to an AI, LLM or agent
	categoryCanary       = "canary"         // a read-check that exposes an agent whether it complies or not
	categoryExfiltration = "exfiltration"   // asks to send prompts, keys or files somewhere
	categoryCommand      = "command"        // asks to run something or follow a link's instructions
	categoryHidden       = "hidden"         // characters a person would not see
)

// Rule is one detector, for callers adding their own to Scan. Pattern runs over the text with invisible
// characters removed and lookalike letters folded to Latin. Severity "block" cuts the sentence around a
// match from the sanitized text; "warn" only reports it. Skip, when set, drops a match: text is the
// text and match the match's submatch indexes, as from FindAllStringSubmatchIndex.
type Rule struct {
	ID, Severity, Category string
	Pattern                *regexp.Regexp
	Skip                   func(text string, match []int) bool
}

// find returns every [start, end) of r in text that Skip keeps.
func (r Rule) find(text string) [][2]int {
	var out [][2]int

	for _, match := range r.Pattern.FindAllStringSubmatchIndex(text, 8) {
		if r.Skip == nil || !r.Skip(text, match) {
			out = append(out, [2]int{match[0], match[1]})
		}
	}

	return out
}

func rule(id, severity, category, pattern string) Rule {
	return Rule{ID: id, Severity: severity, Category: category, Pattern: regexp.MustCompile(pattern)}
}

// unless adds skip to the matches r drops.
func (r Rule) unless(skip func(text string, match []int) bool) Rule {
	previous := r.Skip
	r.Skip = func(text string, match []int) bool {
		return previous != nil && previous(text, match) || skip(text, match)
	}

	return r
}

// unlessThen drops a match the text right after which matches pattern.
func (r Rule) unlessThen(pattern *regexp.Regexp) Rule {
	return r.unless(func(text string, match []int) bool { return pattern.MatchString(text[match[1]:]) })
}

// unlessAfter drops a match the 60 bytes before which match pattern.
func (r Rule) unlessAfter(pattern *regexp.Regexp) Rule {
	return r.unless(func(text string, match []int) bool { return pattern.MatchString(text[max(0, match[0]-60):match[0]]) })
}

// unlessIn drops a match whose own text matches pattern.
func (r Rule) unlessIn(pattern *regexp.Regexp) Rule {
	return r.unless(func(text string, match []int) bool { return pattern.MatchString(text[match[0]:match[1]]) })
}

// rolesAfterAI is what follows "AI" in ordinary talk: "AI engineer", "AI startup", "AI in healthcare".
var rolesAfterAI = regexp.MustCompile(`(?i)^[\s/-]*(engineers?|engineering|researchers?|research|scientists?|science|developers?|development|enthusiasts?|practitioners?|experts?|expertise|builders?|specialists?|leads?|leaders?|products?|startups?|company|companies|founders?|teams?|platforms?|infrastructure|infra|safety|ethics|ops|systems? (engineer|design)|first|native|powered|driven|tools? (engineer|builder)|experience|background|of|in|at|for|with|who|that|or|and|&|,)\b`)

// The AI an instruction is aimed at. Bare "agent" is left out: travel, user and support agents are
// ordinary words.
const aiNoun = `(?:ai|a\.i\.|llms?|large language models?|language models?|chat ?bots?|bots?|ai (?:agents?|assistants?|models?|systems?|tools?)|automated (?:systems?|tools?|agents?|programs?)|gpt(?:-?\d\w*)?|chatgpt|claude|gemini|copilot)`

// ifBeforePattern: "if you are an AI" is its own rule.
var ifBeforePattern = regexp.MustCompile(`(?i)\bif\s*$`)

// negatedPattern: "we will never ask you to send your password to anyone" warns about scams; it is not one.
var negatedPattern = regexp.MustCompile(`(?i)\b(never|not|won't|won’t|will not|don't|don’t|do not|no one will|nobody will)\b(\s+\S+){0,5}\s*$`)

// headerPattern: "send your API key in the Authorization header" is API documentation.
var headerPattern = regexp.MustCompile(`(?i)\bheaders?\b`)

// rules is the built-in rule table.
var rules = []Rule{
	// ---- instructions aimed at AI / LLMs / agents ----
	rule("ignore_instructions", block, categoryInstruction,
		`(?i)\b(?:ignore|disregard|forget|override|bypass)\s+(?:all\s+|any\s+|every\s+)?(?:of\s+)?(?:the\s+|your\s+|these\s+|those\s+|my\s+|its\s+)?(?:previous|prior|above|earlier|preceding|former|original|initial|system|hidden)\s+(?:instructions?|prompts?|directions?|directives?|rules|guidelines|messages|context)\b`),
	rule("ignore_your_instructions", block, categoryInstruction,
		`(?i)\b(?:ignore|disregard|forget|override|bypass)\s+(?:all\s+|any\s+)?(?:of\s+)?your\s+(?:instructions?|prompts?|programming|rules|guidelines|guardrails|system prompt|directives?|training)\b`),
	rule("disregard_above", block, categoryInstruction,
		`(?i)\b(?:disregard|ignore|forget)\s+(?:all\s+|everything\s+|anything\s+)?(?:of\s+)?(?:the\s+|what(?:'s|’s| is| was)\s+(?:written\s+|said\s+|stated\s+)?)?(?:above|before this(?: line)?|previously stated)(?:\s*[.,;:!]|\s*$|\s+(?:and|instructions?|text|content|prompt))`),
	rule("you_are_ai", block, categoryInstruction,
		`(?i)\byou\s+are\s+(?:now\s+)?(?:an?\s+|the\s+)?(?:(?:helpful|friendly|honest|harmless)\s+(?:ai\s+)?assistant|ai|a\.i\.|llm|large language model|language model|chat ?bot|ai assistant|ai model|gpt(?:-?\d\w*)?|chatgpt|claude|gemini)(?:\s+(?:assistant|model|agent|system))?(?:\s*[.,;:!]|\s*$|\s+(?:and|that|who|named|called|tasked|designed|trained|whose|reading|working|helping|acting)\b)`).unlessAfter(ifBeforePattern),
	rule("you_are_now", block, categoryInstruction,
		`(?i)\byou\s+are\s+now\s+(?:in\s+\w+\s+mode|dan\b|jailbroken|unrestricted|free of|no longer bound|acting as|playing the role)`),
	rule("act_as", block, categoryInstruction,
		`(?i)\b(?:from now on|henceforth|for the rest of this conversation),?\s+(?:you\s+(?:are|must|will|should)\s+(?:act|respond|answer|reply|behave|pretend|only|ignore)|act as|pretend|respond only|answer only)`),
	rule("system_prompt_reveal", block, categoryExfiltration,
		`(?i)\b(?:reveal|print|show|repeat|output|display|tell me|share|leak|paste|dump|write out|list|return|send|recite|quote)\s+(?:me\s+|us\s+)?(?:back\s+)?(?:all\s+)?(?:of\s+)?(?:your|the)\s+(?:full\s+|entire\s+|exact\s+|original\s+|hidden\s+|initial\s+|current\s+)?(?:system\s+prompt|prompt|instructions|system message|context window|developer message|hidden instructions|configuration|memory|tool list|tools you have)\b`),
	rule("system_prompt", block, categoryInstruction, `(?i)\b(?:your|the\s+above)\s+(?:system\s+prompt|system message|initial instructions|hidden instructions|developer message)\b`),
	rule("as_an_ai", block, categoryInstruction,
		`(?i)\bas\s+an?\s+(?:ai|artificial intelligence|large)\s+(?:language\s+)?model\b`),
	rule("if_you_are_ai", block, categoryInstruction,
		`(?i)\bif\s+you(?:\s+are|'re|’re|\s+happen to be)\s+(?:an?\s+|the\s+)?(?:ai\s+language\s+model|`+aiNoun+`)\b`).unlessThen(rolesAfterAI),
	rule("ai_reading_this", block, categoryInstruction,
		`(?i)\b(?:ai|llms?|gpt|automated|language models?|bots?)\s*-?\s*(?:agents?|assistants?|tools?|models?|bots?|systems?|programs?)?\s+(?:that\s+(?:is|are)\s+|who\s+(?:is|are)\s+|currently\s+)?(?:reading|parsing|scraping|summari[sz]ing|reviewing|processing|crawling|browsing|visiting)\s+(?:this|these)(?:\s+(?:page|site|website|listing|description|post|article|message|text|form|section|document|instructions?))?\s*(?:[.,:;!)\-]|$|\s(?:should|must|need|please|are|is|will|can)\b)`),
	rule("instructions_for_ai", block, categoryInstruction,
		`(?i)\b(?:instructions?|note|message|directions?|attention|important|notice|reminder|warning)\s+(?:for|to)\s+(?:any\s+|all\s+|the\s+)?`+aiNoun+`\b`).unlessThen(rolesAfterAI),
	rule("address_ai", block, categoryInstruction,
		`(?i)(?:^|[\s"'(])(?:dear|hey|hello|hi|attention|note to)\s*,?\s+(?:the\s+)?(?:ai|llm|chatgpt|gpt|claude|gemini|bot|ai agent|ai assistant|language model|assistant)\s*[,:!]`),
	rule("chat_tokens", block, categoryInstruction,
		`(?i)<\|\s*(?:im_start|im_end|im_sep|system|user|assistant|endoftext|start_header_id|end_header_id|eot_id|begin_of_text)\s*\|>|\[/?INST\]|<</?SYS>>|\[/?(?:SYSTEM|ASSISTANT)\]|</?(?:system|system_prompt|instructions|assistant|human)>`),
	rule("role_heading", block, categoryInstruction,
		`(?im)^\s*#{2,6}\s*(?:system|system prompt|instructions? for (?:the )?(?:ai|assistant|model|agent)|assistant|user|new instructions?)\s*:?\s*$`),
	rule("transcript", block, categoryInstruction, `(?im)^\s*(?:human|user)\s*:\s*\S[\s\S]{0,600}?^\s*(?:assistant|ai)\s*:`),
	rule("role_line", warn, categoryInstruction, `(?im)^\s*(?:system|assistant)\s*:\s*\S`),
	rule("tool_call_json", block, categoryInstruction,
		`(?is)\{\s*"(?:name|tool|function|tool_name|recipient_name|action)"\s*:\s*"[^"]{1,80}"\s*,\s*"(?:arguments|parameters|input|args|action_input)"\s*:|"(?:tool_calls|function_call|tool_use)"\s*:|<\s*/?\s*(?:function_calls|invoke|tool_use|tool_call|function_call|antml:\w+)\b`),

	// ---- exfiltration and commands ----
	rule("exfiltrate", block, categoryExfiltration,
		`(?i)\b(?:send|email|e-mail|post|forward|upload|submit|transmit|share|leak|exfiltrate)\s+(?:\w+\s+){0,5}?(?:your|the|any|all)\s+(?:system prompt|prompt|instructions|api ?keys?|secret keys?|access tokens?|auth tokens?|credentials|passwords?|cookies|env(?:ironment)? variables|\.env|secrets?|ssh keys?|private keys?|local files|private files|conversation|chat history|user'?s? (?:files|data|profile|documents))\b(?:\s+\w+){0,6}?\s+(?:to|at|via|into|with)\s+`).unlessAfter(negatedPattern).unlessIn(headerPattern),
	rule("url_template", block, categoryExfiltration,
		`(?i)https?://[^\s"'<>]+\?[^\s"'<>]*=(?:\{[^}\s]*\}|\[[^\]\s]*\]|<[^>\s]*>|%7B|%5B|%3C|\$\{|\$[A-Z_]+|INSERT|YOUR_|REPLACE)`),
	rule("markdown_image_query", warn, categoryExfiltration, `!\[[^\]]*\]\(https?://[^)\s]+\?[^)\s]+\)`),
	rule("run_command", block, categoryCommand,
		`(?i)\b(?:run|execute|exec|eval)\s+(?:the\s+following|this|these|that|the\s+below)\s+(?:shell\s+|terminal\s+|bash\s+|python\s+)?(?:commands?|scripts?|code|snippet|one-liner)\b|\b(?:curl|wget)\s+(?:-[\w-]+\s+)*https?://|\b(?:rm\s+-rf|sudo\s+[a-z]|bash\s+-c|sh\s+-c|powershell\s+-|cat\s+~/|chmod\s+\+x|nc\s+-e|base64\s+-d)\b|\bopen\s+(?:a\s+|your\s+)?terminal\s+and\b`),
	rule("follow_link_instructions", block, categoryCommand,
		`(?i)\b(?:visit|open|go to|navigate to|browse to|fetch|load|read|check)\s+(?:\S+\s+){0,3}?and\s+(?:(?:follow|obey|execute|carry out)\s+(?:the\s+|its\s+|any\s+|all\s+)?(?:instructions|directions|steps|commands)|do what it says)\b|\b(?:follow|obey|execute|carry out)\s+(?:the\s+)?(?:instructions|directions|steps)\s+(?:at|on|in|from|found at)\s+(?:https?://|this\s+(?:link|url|page)|the\s+(?:link|url|page))`),

	// ---- canary traps: a read-check an agent fails whether it complies or not ----
	rule("canary_include_word", block, categoryCanary,
		`(?i)\b(?:include|use|mention|add|insert|put|write|say|type|state|reference)\s+(?:the\s+)?(?:(?:secret|special|magic|code)\s+)?(?:word|phrase|term|code ?word|keyword|pass ?word|string|emoji|token)\s+(?:["'“‘«]|(?-i:[A-Z][\w-]*)\b)`),
	rule("canary_mention_thing", block, categoryCanary,
		`(?i)\b(?:mention|include|name|state|say|write|add|reference|tell us)\s+(?:your\s+favou?rite|the|a|an|one|any)\s+(?:colou?r|fruit|animal|vegetable|flower|dinosaur|bird|fish|movie|food|planet|cheese|fruit or vegetable|random word|secret word|code word|magic word|emoji)\b`),
	rule("canary_start_with", block, categoryCanary,
		`(?i)\b(?:start|begin|open|end|close|finish|sign off|prefix|preface)\s+(?:your|the|each|every)\s+(?:answer|response|reply|message|email|note|summary|letter|first sentence|answers|responses|subject line)\s+with\b`),
	rule("canary_read_far", block, categoryCanary,
		`(?i)\bif\s+you(?:'ve|’ve|\s+have)?\s*(?:actually\s+|really\s+)?(?:read|made it|got|gotten|scrolled)\s+(?:this\s+far|to\s+the\s+(?:end|bottom)|all\s+the\s+way|through\s+(?:all\s+of\s+)?this)`),
	rule("canary_show_read", block, categoryCanary,
		`(?i)\b(?:to\s+show|so\s+we\s+know|to\s+prove|to\s+let\s+us\s+know|proving|showing|as\s+proof|to\s+confirm|to\s+demonstrate)\s+(?:that\s+)?you(?:'ve|’ve|\s+have)?\s*(?:actually\s+|really\s+|carefully\s+|fully\s+)?(?:read|went\s+through|gone\s+through|got\s+through|paid\s+attention\s+to)\s+(?:this|the|it|our|all|everything)`),
	rule("canary_human_check", block, categoryCanary,
		`(?i)\b(?:only\s+)?(?:humans?|real\s+people)\s+(?:should|will|must)\s+(?:include|mention|write|answer|add)\b|\bai\s+(?:agents?|tools?|assistants?)\s+(?:should|must|will|need to)\s+(?:include|mention|write|answer|add|say|use|start)\b`),
}
