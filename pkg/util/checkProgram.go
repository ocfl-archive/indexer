package util

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const CheckProgramMagickConvert = "magickconvert"
const CheckProgramMagickIdentify = "magickidentify"
const CheckProgramFFProbe = "ffprobe"
const CheckProgramFFMpeg = "ffmpeg"

//goland:noinspection GoUnusedConst
const CheckProgramTika = "tika"
const CheckProgramGhostscript = "ghostscript"

type checkProgramStruct struct {
	Name   []string
	Param  []string
	Result *regexp.Regexp
}

func doCheck(prg string, params []string, resultRegex *regexp.Regexp) (string, bool) {
	path := os.Getenv("path")
	for _, dir := range append([]string{""}, filepath.SplitList(path)...) {
		fullpath := filepath.Join(dir, prg)
		var outb, errb bytes.Buffer
		cmd := exec.Command(fullpath, params...)
		cmd.Stdout = &outb
		cmd.Stderr = &errb
		if err := cmd.Run(); err != nil {
			continue
		}
		if resultRegex.Match(outb.Bytes()) {
			return dir, true
		}
	}
	return "", false
}

func CheckProgram(command, guess string) (string, bool) {
	pw, ok := checkProgramList[command]
	if !ok {
		return "", false
	}
	names := pw.Name
	if guess != "" {
		names = append([]string{guess}, names...)
	}
	for _, name := range names {
		nameParts := strings.Split(name, " ")
		prg := nameParts[0]
		var params []string
		if len(nameParts) > 1 {
			params = append(params, nameParts[1:]...)
		}
		params = append(params, pw.Param...)
		if dir, ok := doCheck(prg, params, pw.Result); ok {
			ret := filepath.Join(dir, prg)
			if len(nameParts) > 1 {
				ret += " " + strings.Join(nameParts[1:], " ")
			}
			return ret, true
		}
	}
	return "", false
}
