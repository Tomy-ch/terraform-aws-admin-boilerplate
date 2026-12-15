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
	state string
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

	topic, err := usEast1TopicExists(c, topicARN)
	if err != nil {
		return err
	}

	alias := "alias/" + shape.usEast1Topic

	key, aliasFound, err := usEast1Key(c, alias)
	if err != nil {
		return err
	}

	fmt.Fprintf(t.out, "# env %s の us-east-1 の撤去の対象\n", o.env)
	fmt.Fprintf(t.out, "  Topic %s: %s\n", shape.usEast1Topic, presence(topic))
	fmt.Fprintf(t.out, "  alias %s: %s\n", alias, presence(aliasFound))

	if aliasFound {
		fmt.Fprintf(t.out, "  鍵（alias の参照先）: 状態 %s\n", key.state)
	}

	schedule := aliasFound && key.state != "PendingDeletion"

	if !topic && !aliasFound {
		fmt.Fprintln(t.out, "✅ Topic と alias はありません。書きません（鍵の削除の予約は済んでいるか、別の経路で消えています）")

		return nil
	}

	if !o.apply {
		fmt.Fprintln(t.out, "書きません。消すには -apply を付けます（setup-ops-notification-us-east-1-retire に APPLY=1）")

		return nil
	}

	fmt.Fprintf(t.out, "Topic を消し、鍵の削除を %s 日の待ちで予約し、alias を消します\n", keyPendingWindowDays)

	if err := t.confirm(o.project); err != nil {
		return err
	}

	if topic {
		if err := c.writeIn(usEast1Region, "sns", "delete-topic", "--topic-arn", topicARN); err != nil {
			return err
		}
	}

	// alias を最後に消す。途中で止まっても、やり直しが alias から鍵を引ける。
	if schedule {
		if err := c.writeIn(usEast1Region, "kms", "schedule-key-deletion", "--key-id", key.id, "--pending-window-in-days", keyPendingWindowDays); err != nil {
			return err
		}
	}

	if aliasFound {
		if err := c.writeIn(usEast1Region, "kms", "delete-alias", "--alias-name", alias); err != nil {
			return err
		}
	}

	fmt.Fprintf(t.out, "✅ env %s の us-east-1 の Topic と alias を消し、鍵の削除を予約しました\n", o.env)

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

	for _, arn := range cfg.SnsTopicArns {
		if arn == topicARN {
			return xerrors.Wrapf(errPrecondition, "Chatbot の構成 %s が us-east-1 の Topic を購読しています。CI の apply が済んでから打ちます", shape.chat)
		}
	}

	return nil
}

func usEast1TopicExists(c *client, arn string) (bool, error) {
	var resp struct {
		Attributes struct {
			TopicArn string `json:"TopicArn"`
		} `json:"Attributes"`
	}

	found, err := c.readOptionalIn(usEast1Region, topicNotFound, &resp, "sns", "get-topic-attributes", "--topic-arn", arn)
	if err != nil {
		return false, quietAWS("sns get-topic-attributes", err)
	}

	if found && resp.Attributes.TopicArn != arn {
		return false, xerrors.Wrap(errAWSResponse, "sns get-topic-attributes: TopicArn が、求めた Topic のものではありません")
	}

	return found, nil
}

// usEast1Key は、alias の参照先の鍵を引く。alias が無ければ false。customer managed でない鍵は errAWSResponse。
func usEast1Key(c *client, alias string) (retireKey, bool, error) {
	var resp struct {
		KeyMetadata struct {
			KeyID      string `json:"KeyId"`
			KeyState   string `json:"KeyState"`
			KeyManager string `json:"KeyManager"`
		} `json:"KeyMetadata"`
	}

	found, err := c.readOptionalIn(usEast1Region, kmsNotFound, &resp, "kms", "describe-key", "--key-id", alias)
	if err != nil {
		return retireKey{}, false, quietAWS("kms describe-key", err)
	}

	if !found {
		return retireKey{}, false, nil
	}

	m := resp.KeyMetadata
	if m.KeyID == "" || m.KeyState == "" || m.KeyManager != "CUSTOMER" {
		return retireKey{}, false, xerrors.Wrap(errAWSResponse, "kms describe-key: "+alias+" の参照先が、customer managed の鍵として読めません")
	}

	return retireKey{id: m.KeyID, state: m.KeyState}, true, nil
}
