package main

import (
	"fmt"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	// keyPendingWindowDays は、us-east-1 の鍵の削除の待ちの日数。Terraform の宣言（deletion_window_in_days）と同じ。
	keyPendingWindowDays = "30"
	kmsNotFound          = "(NotFoundException)"
	schedulerNotFound    = "(ResourceNotFoundException)"
)

// retireKey は、alias から引いた us-east-1 の鍵。
type retireKey struct {
	id    string
	arn   string
	state string
}

// retirePair は、-profiles の1組。
type retirePair struct {
	env     string
	profile string
}

// parseRetirePairs は、「<env>=<profile>」の空白区切りの並びを読む。空、= がちょうど1つでない組、env の形に当たらない組、
// 空の profile、同じ env の重なりのどれかがあれば errUsage。どのアカウントにも打つ前に、並びのすべてを確かめる。
func parseRetirePairs(s string) ([]retirePair, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return nil, xerrors.Wrap(errUsage, "-profiles に <env>=<profile> を空白で区切って渡します")
	}

	pairs := make([]retirePair, 0, len(fields))
	seen := map[string]bool{}

	for _, f := range fields {
		env, profile, found := strings.Cut(f, "=")
		if !found || strings.Contains(profile, "=") || !accountIDsEnv.MatchString(env) || profile == "" {
			return nil, xerrors.Wrapf(errUsage, "%s は <env>=<profile> の形ではありません。どのアカウントにも打ちません", f)
		}

		if seen[env] {
			return nil, xerrors.Wrapf(errUsage, "env %s が2回あります。どのアカウントにも打ちません", env)
		}

		seen[env] = true

		pairs = append(pairs, retirePair{env: env, profile: profile})
	}

	return pairs, nil
}

// retireOpsUsEast1All は、-profiles の組ごとに、env の root の provider の region と、その profile の client で
// retireOpsUsEast1 を走らせる。組の並びと region をすべて読んでから打ち、最初の失敗で止まる。
func retireOpsUsEast1All(o options, c *client, t *terminal) error {
	pairs, err := parseRetirePairs(o.profiles)
	if err != nil {
		return err
	}

	regions := make([]string, len(pairs))

	for i, p := range pairs {
		if regions[i], err = envProviderRegion(o, p.env); err != nil {
			return err
		}
	}

	for i, p := range pairs {
		po := o
		po.env, po.region = p.env, regions[i]
		pc := &client{aws: c.aws, region: regions[i], writes: c.writes, profile: p.profile}

		if err := requireAccountCaller(pc, p.profile, t.out); err != nil {
			return err
		}

		if err := retireOpsUsEast1(po, pc, t); err != nil {
			return xerrors.Wrapf(err, "env %s", p.env)
		}
	}

	return nil
}

// retireOpsUsEast1 は、us-east-1 の Topic を置かなくなった env のアカウントで、CI の apply が state から外した us-east-1 の
// Topic・鍵・alias を、break-glass の role で消す（ops-notification/ADR-0001 決定1。apply の role は鍵と Topic を消せない:
// deployment-identity/ADR-0201 決定18）。-apply が無ければ、前提と対象を読んで出すだけで書かない。
//
// 前提: env の root が us-east-1 の Topic を置かない。資格情報がそのアカウントの break-glass の role のセッションで、provider の
// region の Topic が在る（別のアカウントを見ていない）。CI の apply が済んでいる（同じ apply が消す心拍の us-east-1 の schedule
// group が無く、Chatbot の構成が us-east-1 の Topic を購読していない）。
func retireOpsUsEast1(o options, c *client, t *terminal) error {
	shape, err := readOpsShape(o)
	if err != nil {
		return err
	}

	if shape.placed {
		return xerrors.Wrapf(errPrecondition, "env %s の root は us-east-1 の Topic を置きます（notify_global_metric_alarms が true）。消しません", o.env)
	}

	caller, err := readCaller(c)
	if err != nil {
		return quietAWS("sts get-caller-identity", err)
	}

	if err := requireBreakGlass(o, c, caller); err != nil {
		return err
	}

	if err := requireEnvAccount(o, c, caller); err != nil {
		return err
	}

	found, err := hasOpsTopic(o, c, caller, shape)
	if err != nil {
		return err
	}

	if !found {
		return xerrors.Wrapf(errPrecondition, "資格情報のアカウントに env %s の provider の region の Topic がありません。別のアカウントを見ています", o.env)
	}

	topicARN := "arn:" + caller.partition + ":sns:" + usEast1Region + ":" + caller.account + ":" + shape.usEast1Topic

	if err := requireApplied(c, shape, topicARN); err != nil {
		return err
	}

	topic, topicKey, err := usEast1Topic(c, topicARN)
	if err != nil {
		return err
	}

	alias := "alias/" + shape.usEast1Topic

	key, aliasFound, err := usEast1Key(c, alias)
	if err != nil {
		return err
	}

	// 予約する鍵は Topic の暗号化の鍵とする。alias が別の鍵を指していれば、どちらも消さずに止まる。
	if topic && aliasFound && key.arn != topicKey {
		return xerrors.Wrapf(errPrecondition, "alias %s の参照先が、Topic %s の暗号化の鍵ではありません。手で確かめます", alias, shape.usEast1Topic)
	}

	keyFound := aliasFound

	// alias が無ければ Topic の鍵を引く。予約の後の待ちを過ぎて鍵が消えていれば、Topic だけを消す。
	if topic && !aliasFound {
		if key, keyFound, err = describeRetireKey(c, topicKey); err != nil {
			return err
		}
	}

	fmt.Fprintf(t.out, "# env %s の us-east-1 の撤去の対象\n", o.env)
	fmt.Fprintf(t.out, "  Topic %s: %s\n", shape.usEast1Topic, presence(topic))
	fmt.Fprintf(t.out, "  alias %s: %s\n", alias, presence(aliasFound))

	if keyFound {
		fmt.Fprintf(t.out, "  鍵（Topic の暗号化の鍵）: 状態 %s\n", key.state)
	}

	schedule := keyFound && key.state != "PendingDeletion"

	if !topic && !aliasFound {
		fmt.Fprintln(t.out, "✅ Topic と alias はありません。書きません（鍵の削除の予約は済んでいるか、別の経路で消えています）")

		return nil
	}

	if !o.apply {
		fmt.Fprintln(t.out, "書きません。消すには -apply を付けます（setup-ops-notification-us-east-1-retire に APPLY=1）")

		return nil
	}

	fmt.Fprintf(t.out, "在るものについて、鍵の削除を %s 日の待ちで予約し、Topic を消し、alias を消します\n", keyPendingWindowDays)

	if err := t.confirm(o.project); err != nil {
		return err
	}

	// 鍵の予約を先に、alias を最後にする。途中で止まっても、やり直しが残った Topic か alias から鍵を引ける。
	if schedule {
		if err := c.writeIn(usEast1Region, "kms", "schedule-key-deletion", "--key-id", key.id, "--pending-window-in-days", keyPendingWindowDays); err != nil {
			return err
		}
	}

	if topic {
		if err := c.writeIn(usEast1Region, "sns", "delete-topic", "--topic-arn", topicARN); err != nil {
			return err
		}
	}

	if aliasFound {
		if err := c.writeIn(usEast1Region, "kms", "delete-alias", "--alias-name", alias); err != nil {
			return err
		}
	}

	fmt.Fprintf(t.out, "✅ env %s の us-east-1 の Topic・alias・鍵の削除の予約を済ませました\n", o.env)

	return nil
}

func presence(found bool) string {
	if found {
		return "在る"
	}

	return "無い"
}

// requireBreakGlass は、資格情報がそのアカウントの <project>-break-glass の role のセッションであることを求める。
func requireBreakGlass(o options, c *client, caller auditCaller) error {
	var who struct {
		Arn string `json:"Arn"`
	}

	if err := c.read(&who, "sts", "get-caller-identity"); err != nil {
		return quietAWS("sts get-caller-identity", err)
	}

	if !strings.HasPrefix(who.Arn, "arn:"+caller.partition+":sts::"+caller.account+":assumed-role/"+o.project+"-break-glass/") {
		return xerrors.Wrapf(errPrecondition, "資格情報が env %s のアカウントの %s-break-glass の role のセッションではありません", o.env, o.project)
	}

	return nil
}

// requireEnvAccount は、資格情報のアカウントが、組織の管理アカウントが共有するメンバーアカウントの ID の parameter で env に
// 当たるアカウントであることを求める（同じ組織の別の env の profile を渡す誤りを止める）。
func requireEnvAccount(o options, c *client, caller auditCaller) error {
	org, err := readOrgIdentity(c)
	if err != nil {
		return err
	}

	ids, err := readAccountIDs(c, caller.partition, o.project, org.management)
	if err != nil {
		return err
	}

	if ids[o.env] != caller.account {
		return xerrors.Wrapf(errPrecondition, "資格情報のアカウントが、組織の env %s のアカウントではありません", o.env)
	}

	return nil
}

// requireApplied は、CI の apply が済んだことを、同じ apply が消す心拍の us-east-1 の schedule group が無いことと、Chatbot の
// 構成が us-east-1 の Topic を購読していないことで確かめる。
func requireApplied(c *client, shape opsShape, topicARN string) error {
	var group struct {
		Name string `json:"Name"`
	}

	found, err := c.readOptionalIn(usEast1Region, schedulerNotFound, &group, "scheduler", "get-schedule-group", "--name", shape.usEast1Group)
	if err != nil {
		return quietAWS("scheduler get-schedule-group", err)
	}

	if found {
		return xerrors.Wrapf(errPrecondition, "us-east-1 の schedule group %s が在ります。CI の apply で state から外れたことを確かめてから打ちます", shape.usEast1Group)
	}

	cfg, err := findChatConfiguration(c, shape)
	if err != nil {
		return err
	}

	if cfg.SnsTopicArns == nil {
		return xerrors.Wrapf(errAWSResponse, "chatbot describe-slack-channel-configurations: 構成 %s の SnsTopicArns がありません", shape.chat)
	}

	for _, arn := range cfg.SnsTopicArns {
		if arn == topicARN {
			return xerrors.Wrapf(errPrecondition, "Chatbot の構成 %s が us-east-1 の Topic を購読しています。CI の apply が済んでから打ちます", shape.chat)
		}
	}

	return nil
}

// usEast1Topic は、Topic が在るかと、その暗号化の鍵（KmsMasterKeyId。Terraform は鍵の ARN を書く）を読む。
func usEast1Topic(c *client, arn string) (bool, string, error) {
	var resp struct {
		Attributes struct {
			TopicArn       string `json:"TopicArn"`
			KmsMasterKeyID string `json:"KmsMasterKeyId"`
		} `json:"Attributes"`
	}

	found, err := c.readOptionalIn(usEast1Region, topicNotFound, &resp, "sns", "get-topic-attributes", "--topic-arn", arn)
	if err != nil {
		return false, "", quietAWS("sns get-topic-attributes", err)
	}

	if !found {
		return false, "", nil
	}

	if resp.Attributes.TopicArn != arn || !strings.HasPrefix(resp.Attributes.KmsMasterKeyID, "arn:") {
		return false, "", xerrors.Wrap(errAWSResponse, "sns get-topic-attributes: TopicArn か、鍵の ARN の KmsMasterKeyId を読めません")
	}

	return true, resp.Attributes.KmsMasterKeyID, nil
}

// usEast1Key は、alias の参照先の鍵を引く。alias が無ければ false。
func usEast1Key(c *client, alias string) (retireKey, bool, error) {
	return describeRetireKey(c, alias)
}

// describeRetireKey は、鍵を読む。NotFound なら「無い」。customer managed でない鍵は errAWSResponse。
func describeRetireKey(c *client, id string) (retireKey, bool, error) {
	var resp struct {
		KeyMetadata struct {
			KeyID      string `json:"KeyId"`
			Arn        string `json:"Arn"`
			KeyState   string `json:"KeyState"`
			KeyManager string `json:"KeyManager"`
		} `json:"KeyMetadata"`
	}

	found, err := c.readOptionalIn(usEast1Region, kmsNotFound, &resp, "kms", "describe-key", "--key-id", id)
	if err != nil {
		return retireKey{}, false, quietAWS("kms describe-key", err)
	}

	if !found {
		return retireKey{}, false, nil
	}

	m := resp.KeyMetadata
	if m.KeyID == "" || m.Arn == "" || m.KeyState == "" || m.KeyManager != "CUSTOMER" {
		return retireKey{}, false, xerrors.Wrap(errAWSResponse, "kms describe-key: "+id+" が、customer managed の鍵として読めません")
	}

	return retireKey{id: m.KeyID, arn: m.Arn, state: m.KeyState}, true, nil
}
