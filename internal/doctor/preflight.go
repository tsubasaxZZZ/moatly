package doctor

// Preflight は、起動の前に流す確かめ（runtime・machine・llm・model・api_key）。
// 設定は読むが、config の項目は返さない（設定の誤りは起動の読み込みが止める）。profiles・images も流さない（images は起動が作る）。
func Preflight(h Host) Report {
	s := &state{h: h}
	s.checkConfig()
	return Report{Checks: []Check{s.checkRuntime(), s.checkMachine(), s.checkLLM(), s.checkModel(), s.checkAPIKey()}}
}

// ShellOK は、moatly --shell を起動してよいか。シェルは LLM を使わないので、runtime と machine だけを見る
// （llm・model・api_key の問題は WriteShellWarnings で知らせるだけ）。
func (r Report) ShellOK() bool {
	for _, c := range r.Checks {
		if (c.ID == "runtime" || c.ID == "machine") && c.Status == Fail {
			return false
		}
	}
	return true
}
