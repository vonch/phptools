package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"phptools/internal/model"
	"phptools/internal/sites"
)

const maxSiteUserINIBytes = 1 << 20

type openBasedirLine struct {
	start int
	end   int
	value string
	quote byte
}

func inspectSiteOpenBasedir(site, validated model.Site) (model.HealthItem, bool) {
	item, found, _, _, _ := inspectSiteOpenBasedirDetailed(site, validated)
	return item, found
}

func inspectSiteOpenBasedirDetailed(site, validated model.Site) (model.HealthItem, bool, string, []byte, openBasedirLine) {
	base := model.HealthItem{
		ID:         "site:" + site.ID + ":open_basedir",
		TargetID:   site.ID,
		TargetName: site.Name,
		Check:      "PHP 文件访问范围",
	}
	path, content, missing, err := readSiteUserINI(filepath.Join(validated.Root, validated.Entry))
	if missing {
		return model.HealthItem{}, false, path, nil, openBasedirLine{}
	}
	if err != nil {
		base.Status = "warning"
		base.Message = "无法安全读取站点入口目录的 .user.ini：" + err.Error()
		base.Suggestion = "请检查入口目录和 .user.ini 文件；确认配置归属后手动核对 open_basedir。"
		return base, true, path, nil, openBasedirLine{}
	}
	line, found, parseErr := findOpenBasedirLine(content)
	if !found {
		return model.HealthItem{}, false, path, content, openBasedirLine{}
	}
	if parseErr != nil {
		base.Status = "warning"
		base.Message = "站点 .user.ini 中的 open_basedir 格式无法安全识别。"
		base.Suggestion = "请手动核对 open_basedir，确认后将站点入口目录加入允许路径。"
		return base, true, path, content, openBasedirLine{}
	}
	if openBasedirAllows(line.value, filepath.Join(validated.Root, validated.Entry)) {
		base.Status = "ok"
		base.Message = "open_basedir 已允许访问站点入口目录。"
		return base, true, path, content, line
	}
	base.Status = "warning"
	base.Message = "站点 .user.ini 的 open_basedir 未包含当前入口目录，PHP 可能无法加载 index.php。"
	base.Suggestion = "点击修复会保留原有允许路径，并只把此站点的入口目录加入 open_basedir。PHP 会按 user_ini.cache_ttl 刷新配置，默认缓存周期为 300 秒。"
	base.Repairable = true
	base.RepairID = base.ID
	return base, true, path, content, line
}

func readSiteUserINI(documentRoot string) (string, []byte, bool, error) {
	resolvedRoot, err := filepath.EvalSymlinks(documentRoot)
	if err != nil {
		return "", nil, false, fmt.Errorf("无法确认站点入口目录：%w", err)
	}
	rootInfo, err := os.Lstat(resolvedRoot)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return "", nil, false, errors.New("入口目录不存在或包含链接、特殊文件")
	}
	path := filepath.Join(resolvedRoot, ".user.ini")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil, true, nil
	}
	if err != nil {
		return path, nil, false, fmt.Errorf("无法检查文件：%w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return path, nil, false, errors.New("文件不是普通文件，拒绝自动读取或修改")
	}
	if info.Size() > maxSiteUserINIBytes {
		return path, nil, false, errors.New("文件超过 1 MB，拒绝自动处理")
	}
	file, err := os.Open(path)
	if err != nil {
		return path, nil, false, fmt.Errorf("无法打开文件：%w", err)
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil || !os.SameFile(info, openedInfo) {
		return path, nil, false, errors.New("文件在检查期间发生变化")
	}
	content, err := io.ReadAll(io.LimitReader(file, maxSiteUserINIBytes+1))
	if err != nil {
		return path, nil, false, fmt.Errorf("无法读取文件：%w", err)
	}
	if len(content) > maxSiteUserINIBytes {
		return path, nil, false, errors.New("文件超过 1 MB，拒绝自动处理")
	}
	return path, content, false, nil
}

func findOpenBasedirLine(content []byte) (openBasedirLine, bool, error) {
	text := string(content)
	lines := strings.SplitAfter(text, "\n")
	offset := 0
	sectionSeen := false
	var found []openBasedirLine
	for _, raw := range lines {
		lineText := strings.TrimSuffix(raw, "\n")
		lineText = strings.TrimSuffix(lineText, "\r")
		trimmed := strings.TrimSpace(lineText)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			offset += len(raw)
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			sectionSeen = true
			offset += len(raw)
			continue
		}
		equal := strings.IndexByte(lineText, '=')
		if equal < 0 {
			offset += len(raw)
			continue
		}
		key := strings.TrimSpace(strings.TrimPrefix(lineText[:equal], "\ufeff"))
		if !strings.EqualFold(key, "open_basedir") {
			offset += len(raw)
			continue
		}
		if sectionSeen {
			return openBasedirLine{}, true, errors.New(".user.ini 中存在配置区段")
		}
		setting, err := parseOpenBasedirAssignment(lineText, offset, equal)
		if err != nil {
			return openBasedirLine{}, true, err
		}
		found = append(found, setting)
		offset += len(raw)
	}
	if len(found) == 0 {
		return openBasedirLine{}, false, nil
	}
	if len(found) != 1 {
		return openBasedirLine{}, true, errors.New("存在多条 open_basedir 配置")
	}
	return found[0], true, nil
}

func parseOpenBasedirAssignment(text string, lineStart, equal int) (openBasedirLine, error) {
	rhs := text[equal+1:]
	leading := len(rhs) - len(strings.TrimLeft(rhs, " \t"))
	valueText := rhs[leading:]
	if valueText == "" || strings.TrimSpace(valueText) == "" {
		return openBasedirLine{start: lineStart + equal + 1 + leading, end: lineStart + equal + 1 + leading}, nil
	}
	if valueText[0] == '"' || valueText[0] == '\'' {
		quote := valueText[0]
		close := -1
		for index := 1; index < len(valueText); index++ {
			if valueText[index] == quote && valueText[index-1] != '\\' {
				close = index
				break
			}
		}
		if close < 1 {
			return openBasedirLine{}, errors.New("引号未闭合或包含转义内容")
		}
		suffix := strings.TrimSpace(valueText[close+1:])
		if suffix != "" && !strings.HasPrefix(suffix, ";") && !strings.HasPrefix(suffix, "#") {
			return openBasedirLine{}, errors.New("引号后的内容无法识别")
		}
		return openBasedirLine{
			start: lineStart + equal + 1 + leading,
			end:   lineStart + equal + 1 + leading + close + 1,
			value: valueText[1:close],
			quote: quote,
		}, nil
	}
	trimmed := strings.TrimRight(valueText, " \t")
	if strings.ContainsAny(trimmed, "#;\"'") {
		return openBasedirLine{}, errors.New("未加引号的值含有分隔符或注释")
	}
	return openBasedirLine{
		start: lineStart + equal + 1 + leading,
		end:   lineStart + equal + 1 + leading + len(trimmed),
		value: trimmed,
	}, nil
}

func openBasedirAllows(value, documentRoot string) bool {
	if strings.TrimSpace(value) == "" {
		return true
	}
	for _, entry := range strings.Split(value, string(os.PathListSeparator)) {
		entry = strings.TrimSpace(entry)
		if entry == "" || !filepath.IsAbs(filepath.FromSlash(entry)) {
			continue
		}
		if sitePathWithin(filepath.Clean(filepath.FromSlash(entry)), filepath.Clean(documentRoot)) {
			return true
		}
	}
	return false
}

func sitePathWithin(base, target string) bool {
	relative, err := filepath.Rel(filepath.Clean(base), filepath.Clean(target))
	if err != nil || filepath.IsAbs(relative) {
		return false
	}
	return relative == "." || relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func appendSiteOpenBasedir(content []byte, line openBasedirLine, documentRoot string) ([]byte, error) {
	if line.start < 0 || line.end < line.start || line.end > len(content) {
		return nil, errors.New("open_basedir 配置位置已变化")
	}
	value := line.value
	trimmed := strings.TrimRight(value, " \t")
	trailing := value[len(trimmed):]
	if trimmed != "" && !strings.HasSuffix(trimmed, string(os.PathListSeparator)) {
		trimmed += string(os.PathListSeparator)
	}
	trimmed += filepath.ToSlash(documentRoot)
	value = trimmed + trailing
	quote := line.quote
	if quote == 0 {
		quote = '"'
	}
	replacement := append([]byte{quote}, []byte(value)...)
	replacement = append(replacement, quote)
	updated := make([]byte, 0, len(content)+len(replacement)-(line.end-line.start))
	updated = append(updated, content[:line.start]...)
	updated = append(updated, replacement...)
	updated = append(updated, content[line.end:]...)
	return updated, nil
}

func (a *App) repairSiteOpenBasedir(ctx context.Context, targetID string) (model.HealthItem, error) {
	a.mu.RLock()
	allSites := append([]model.Site{}, a.data.Sites...)
	instances := append([]model.Instance{}, a.data.Instances...)
	var site model.Site
	found := false
	for _, candidate := range allSites {
		if candidate.ID == targetID {
			site, found = candidate, true
			break
		}
	}
	a.mu.RUnlock()
	if !found {
		return model.HealthItem{}, errors.New("站点已不存在，请重新检测")
	}
	if err := ctx.Err(); err != nil {
		return model.HealthItem{}, err
	}
	if !site.Enabled || site.PHPInstanceID == "" {
		return model.HealthItem{}, errors.New("站点当前未启用 PHP，无法修复此配置")
	}
	phpFound := false
	for _, instance := range instances {
		if instance.ID == site.PHPInstanceID && instance.Kind == "php" {
			phpFound = true
			break
		}
	}
	if !phpFound {
		return model.HealthItem{}, errors.New("站点关联的 PHP 实例已变化，请重新检测")
	}
	validated, err := sites.Validate(site, allSites, instances)
	if err != nil {
		return model.HealthItem{}, fmt.Errorf("站点配置已变化，无法修复：%w", err)
	}
	item, exists, path, original, line := inspectSiteOpenBasedirDetailed(site, validated)
	if !exists || item.Status != "warning" || !item.Repairable {
		return model.HealthItem{}, errors.New("检测结果已变化，请重新检测后再修复")
	}
	updated, err := appendSiteOpenBasedir(original, line, filepath.Join(validated.Root, validated.Entry))
	if err != nil {
		return model.HealthItem{}, fmt.Errorf("无法更新 open_basedir：%w", err)
	}
	if bytes.Equal(original, updated) {
		return model.HealthItem{}, errors.New("站点配置未发生变化，请重新检测")
	}
	if err := ctx.Err(); err != nil {
		return model.HealthItem{}, err
	}
	if err := writeSiteINIAtomically(path, original, updated); err != nil {
		return model.HealthItem{}, fmt.Errorf("无法保存站点 .user.ini：%w", err)
	}
	verified, exists, _, _, _ := inspectSiteOpenBasedirDetailed(site, validated)
	if !exists || verified.Status != "ok" {
		return model.HealthItem{}, errors.New("配置已写入，但重新检查未能确认站点目录已加入 open_basedir")
	}
	item.Status = "repaired"
	item.Message = "已保留原有允许路径，并将此站点的入口目录加入 open_basedir。PHP 会按 user_ini.cache_ttl 刷新配置，默认缓存周期为 300 秒。"
	item.Suggestion = ""
	item.Repairable = false
	item.RepairID = ""
	return item, nil
}

func writeSiteINIAtomically(path string, original, updated []byte) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("无法确认原文件：%w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return errors.New("原文件不是普通文件，拒绝覆盖")
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("无法重新读取原文件：%w", err)
	}
	if !bytes.Equal(current, original) {
		return errors.New("文件在修复期间已被修改，请重新检测")
	}
	parent := filepath.Dir(path)
	parentInfo, err := os.Lstat(parent)
	if err != nil || !parentInfo.IsDir() || parentInfo.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return errors.New("入口目录发生变化，拒绝覆盖文件")
	}
	temporary, err := os.CreateTemp(parent, ".php-tools-user-ini-*.tmp")
	if err != nil {
		return fmt.Errorf("无法创建临时配置文件：%w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(info.Mode().Perm()); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("无法保留原文件权限：%w", err)
	}
	if _, err := temporary.Write(updated); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("无法写入新配置：%w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("无法保存新配置：%w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("无法关闭新配置：%w", err)
	}
	currentInfo, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, currentInfo) {
		return errors.New("原文件在修复期间已被替换，请重新检测")
	}
	current, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(current, original) {
		return errors.New("原文件在修复期间已被修改，请重新检测")
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("无法替换原配置：%w", err)
	}
	result, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(result, updated) {
		return errors.New("配置替换后校验失败")
	}
	return nil
}
