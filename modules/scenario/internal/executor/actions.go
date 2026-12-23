package executor

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"strings"
	"system1/scenario/internal/expressions"
)

func (r *run) writeVariable(kind, path string, value any) error {
	namespace, suffix, _ := strings.Cut(path, ".")
	target := r.Variables.Input
	switch namespace {
	case "input":
	case "state":
		target = r.Variables.State
	case "dialog":
		if r.Recipient.DialogID == "" {
			return errors.New("dialog variables require a dialog")
		}
		target = r.Dialog.values
	default:
		return fmt.Errorf("Invalid variable path %q", path)
	}
	root := maps.Clone(target)
	if root == nil {
		root = map[string]any{}
	}
	target = root
	keys := strings.Split(suffix, ".")
	for _, key := range keys[:len(keys)-1] {
		child, exists := target[key]
		if !exists {
			child = map[string]any{}
		}
		mapping, ok := child.(map[string]any)
		if !ok {
			return fmt.Errorf("Variable path %q crosses a scalar", path)
		}
		copy := maps.Clone(mapping)
		target[key] = copy
		target = copy
	}
	key := keys[len(keys)-1]
	if kind == "add_value" {
		delta, ok := value.(float64)
		if !ok {
			return errors.New("add_value requires a number")
		}
		if current, exists := target[key]; exists {
			number, ok := current.(float64)
			if !ok {
				return fmt.Errorf("Variable %q is not a number", path)
			}
			delta += number
		}
		if math.IsInf(delta, 0) {
			return errors.New("add_value overflowed")
		}
		value = delta
	}
	target[key] = value
	switch namespace {
	case "input":
		r.Variables.Input = root
	case "state":
		r.Variables.State = root
	case "dialog":
		r.Dialog.values, r.Dialog.dirty = root, true
	}
	return nil
}

func (r *run) message(p parameters, eventText string) (storedMessage, error) {
	message := storedMessage{BlockId: r.BlockID}
	if p.Text != nil {
		value, err := r.resolve(p.Text, eventText)
		if err != nil {
			return message, err
		}
		text, ok := value.(string)
		if notice := r.invoiceLinkText(p.Text, text); ok && notice != "" {
			text = notice
		}
		if !ok || (text == "" && p.FileIDs == nil) {
			return message, errors.New("send_message text must resolve to a non-empty string")
		}
		if p.SyntaxVersion == 2 {
			if _, literal := p.Text.(string); literal {
				text, err = expressions.Template(text, func(src string) (any, error) { return r.evaluate(src, eventText, nil) })
				if err != nil {
					return message, err
				}
			}
		}
		message.Text = text
	} else if p.Media != nil {
		value, err := r.resolve(p.Media, eventText)
		if err != nil {
			return message, err
		}
		media, ok := value.(map[string]any)
		if !ok || media["kind"] == nil {
			return message, errors.New("send_message media reference must resolve to a media object")
		}
		if r.Recipient.DialogID != "" {
			id, _ := media["id"].(string)
			p.FileIDs = []any{id}
		}
		message.Media, err = json.Marshal(media)
		if err != nil {
			return message, err
		}
	}

	if p.FileIDs != nil {
		ids, err := r.messageFileIDs(p.FileIDs, eventText)
		if err != nil {
			return message, err
		}
		message.FileIDs = ids
	}
	if len(message.FileIDs) == 0 && strings.TrimSpace(message.Text) == "" && (r.Recipient.DialogID != "" || p.Media == nil) {
		return message, errors.New("send_message requires text or files")
	}

	if len(p.Buttons) != 0 {
		buttons := make([]map[string]any, 0, len(p.Buttons))
		for _, spec := range p.Buttons {
			button := maps.Clone(spec)
			if rawURL, exists := spec["url"]; exists {
				value, err := r.resolve(rawURL, eventText)
				if err != nil {
					return message, err
				}
				link, ok := value.(string)
				if ok && link == "" {
					if notice := r.invoiceLinkText(rawURL, link); notice != "" {
						message.Text = notice
						continue
					}
				}
				if !ok || link == "" {
					return message, errors.New("Button URL reference must resolve to a URL")
				}
				parsed, err := url.Parse(link)
				if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http" && parsed.Scheme != "tg") {
					return message, errors.New("Button URL must use HTTP, HTTPS or tg")
				}
				button["url"] = link
			}
			buttons = append(buttons, button)
		}
		if len(buttons) == 0 {
			return message, nil
		}
		encoded, err := json.Marshal(buttons)
		if err != nil {
			return message, err
		}
		message.Buttons = encoded
	}
	return message, nil
}

func (r *run) paymentID(p parameters, eventText string) (string, error) {
	value, err := r.resolve(p.PaymentID, eventText)
	if err != nil {
		return "", err
	}
	id, ok := value.(string)
	if !ok || id == "" {
		return "", errors.New("wait_payment requires a payment identifier")
	}
	return id, nil
}

func (r *run) invoiceAmount(paymentID string) any {
	for _, value := range r.Data.Results {
		invoice, ok := value.(map[string]any)
		if ok && invoice["paymentId"] == paymentID {
			return invoice["amount"]
		}
	}
	return nil
}
