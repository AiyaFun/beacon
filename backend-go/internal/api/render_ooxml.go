package api

// 最小 OOXML 本地渲染（对位 TS 无 Key 本地渲染路的子集）：docx 段落文档、pptx 按标题切页。
// 隐式 AIGC 标识写 docProps/core.xml（producer 字段），显式标识已由 ensureAIGCGo 进正文。

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
)

func xmlEsc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")
	return r.Replace(s)
}

func renderDocx(title, content string) ([]byte, error) {
	var paras strings.Builder
	paras.WriteString(fmt.Sprintf(`<w:p><w:r><w:rPr><w:b/><w:sz w:val="32"/></w:rPr><w:t>%s</w:t></w:r></w:p>`, xmlEsc(title)))
	for _, line := range strings.Split(content, "\n") {
		paras.WriteString(fmt.Sprintf(`<w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlEsc(line)))
	}
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + paras.String() + `</w:body></w:document>`
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`,
		"word/document.xml":   doc,
		"docProps/core.xml":   `<?xml version="1.0"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"><cp:category>AIGC</cp:category><dc:description xmlns:dc="http://purl.org/dc/elements/1.1/">generated-with-ai</dc:description></cp:coreProperties>`,
	}
	return zipFiles(files)
}

func renderPptx(title, content string) ([]byte, error) {
	// 按空行切页，每页标题取首行；pptx 结构为最小可打开集（presentation + 若干 slide）。
	blocks := splitCards(content)
	files := map[string]string{
		"[Content_Types].xml": "",
		"_rels/.rels":         `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"docProps/core.xml":   `<?xml version="1.0"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"><cp:category>AIGC</cp:category></cp:coreProperties>`,
	}
	var slideIDs, overrides strings.Builder
	for i, b := range blocks {
		n := i + 1
		text, _ := b["text"].(string)
		lines := strings.Split(text, "\n")
		slideTitle := title
		if len(lines) > 0 && strings.TrimSpace(lines[0]) != "" {
			slideTitle = strings.TrimSpace(lines[0])
			lines = lines[1:]
		}
		slideIDs.WriteString(fmt.Sprintf(`<p:sldId id="%d" r:id="rId%d"/>`, 256+n, n+1))
		overrides.WriteString(fmt.Sprintf(`<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, n))
		var txBody strings.Builder
		txBody.WriteString(fmt.Sprintf(`<p:sp><p:txBody><a:p><a:r><a:t>%s</a:t></a:r></a:p>`, xmlEsc(slideTitle)))
		for _, ln := range lines {
			txBody.WriteString(fmt.Sprintf(`<a:p><a:r><a:t>%s</a:t></a:r></a:p>`, xmlEsc(ln)))
		}
		txBody.WriteString(`</p:txBody></p:sp>`)
		files[fmt.Sprintf("ppt/slides/slide%d.xml", n)] = `<?xml version="1.0"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/></p:nvGrpSpPr>` + txBody.String() + `</p:spTree></p:cSld></p:sld>`
	}
	files["ppt/presentation.xml"] = `<?xml version="1.0"?><p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldIdLst>` + slideIDs.String() + `</p:sldIdLst></p:presentation>`
	var rels strings.Builder
	for i := range blocks {
		rels.WriteString(fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>`, i+2, i+1))
	}
	files["ppt/_rels/presentation.xml.rels"] = `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() + `</Relationships>`
	files["[Content_Types].xml"] = `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>` + overrides.String() + `</Types>`
	return zipFiles(files)
}

func zipFiles(files map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// 固定顺序保证可复现
	order := []string{"[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "word/document.xml", "ppt/presentation.xml", "ppt/_rels/presentation.xml.rels"}
	written := map[string]bool{}
	write := func(name string) error {
		c, ok := files[name]
		if !ok {
			return nil
		}
		written[name] = true
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(c))
		return err
	}
	for _, n := range order {
		if err := write(n); err != nil {
			return nil, err
		}
	}
	for n := range files {
		if !written[n] {
			if err := write(n); err != nil {
				return nil, err
			}
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
