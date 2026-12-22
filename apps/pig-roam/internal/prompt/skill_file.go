package prompt

// Ported from apps/p4/plugins/prompt/skill-file.ts.

// SkillFile holds the parsed fields and body of a SKILL.md file (skill-file.ts:7-12).
type SkillFile struct {
	Name                   string
	HasName                bool
	Description            string
	HasDescription         bool
	DisableModelInvocation bool
	Body                   string
}

// ParseSkillFile parses a SKILL.md file's text as pi reads it (skill-file.ts:15-23).
func ParseSkillFile(text string) SkillFile {
	fm := FrontmatterOf(text)
	nameVal, nameOk := fm.Fields["name"]
	name, hasName := NonEmpty(nameVal, nameOk)

	descVal, descOk := fm.Fields["description"]
	desc, hasDesc := NonEmpty(descVal, descOk)

	dmi := isYAMLTrue(fm.Fields["disable-model-invocation"])
	return SkillFile{
		Name:                   name,
		HasName:                hasName,
		Description:            desc,
		HasDescription:         hasDesc,
		DisableModelInvocation: dmi,
		Body:                   fm.Body,
	}
}

func isYAMLTrue(v string) bool {
	return v == "true" || v == "True" || v == "TRUE"
}
