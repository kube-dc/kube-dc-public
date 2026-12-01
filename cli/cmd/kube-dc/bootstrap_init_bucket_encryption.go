package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	"gopkg.in/yaml.v3"
)

const rgwTokenKey = "RGW_SSE_S3_TOKEN"
const bucketEncryptionVerified = "storage.kube-dc.com/installer-encryption-verified"

func configureBootstrapBucketEncryption(ctx context.Context, o *clusterinit.InitOptions, session *bootstrap.Session, gitToken string, out io.Writer, root []byte) error {
	issuer, ok := session.OpenBao.(interface {
		CreateRGWToken(context.Context, []byte) ([]byte, error)
	})
	if !ok {
		return errors.New("the OpenBao adapter cannot issue an RGW token")
	}
	git, ok := session.Git.(ports.GitIsolatedClient)
	if !ok {
		return errors.New("the Fleet adapter cannot commit encryption configuration")
	}
	before, err := git.Checkout(ctx, o.Repo)
	if err != nil {
		return err
	}
	work, discard, err := git.Isolate(ctx, o.Repo, before.SHA)
	if err != nil {
		return err
	}
	defer discard()
	if err := clusterinit.WriteBucketEncryption(work, o.Name, io.Discard); err != nil {
		return err
	}
	secretsPath := filepath.Join(work, "clusters", o.Name, "secrets.enc.yaml")
	hasToken, err := hasEncryptedRGWToken(secretsPath)
	if err != nil {
		return err
	}
	if !hasToken {
		token, err := issuer.CreateRGWToken(ctx, root)
		if err != nil {
			return err
		}
		defer clear(token)
		if err := session.SOPS.SetStringData(ctx, secretsPath, rgwTokenKey, token); err != nil {
			return fmt.Errorf("encrypt RGW credential with SOPS: %w", err)
		}
	}
	msg := fmt.Sprintf("feat(%s): configure RGW bucket encryption", o.Name)
	commit, err := git.CommitIsolated(ctx, o.Repo, work, msg, before.SHA, nil)
	if errors.Is(err, ports.ErrNothingToCommit) {
		if o.NoPush {
			return nil
		}
		return git.PushCommit(ctx, o.Repo, gitToken, before, nil)
	}
	if err != nil {
		return err
	}
	if !o.NoPush {
		if err := git.PushCommit(ctx, o.Repo, gitToken, ports.Checkout{Branch: before.Branch, SHA: commit}, nil); err != nil {
			return err
		}
	}
	if err := git.Advance(ctx, o.Repo, before, commit); err != nil {
		return err
	}
	fmt.Fprintln(out, "[finalize] RGW Transit credential encrypted and bucket encryption configuration committed")
	return nil
}

func hasEncryptedRGWToken(path string) (bool, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	defer clear(body)
	var doc struct {
		StringData map[string]string `yaml:"stringData"`
		SOPS       yaml.Node         `yaml:"sops"`
	}
	if yaml.Unmarshal(body, &doc) != nil || doc.SOPS.Kind != yaml.MappingNode {
		return false, errors.New("RGW credentials require a SOPS-encrypted cluster Secret")
	}
	value, exists := doc.StringData[rgwTokenKey]
	if exists && !strings.HasPrefix(value, "ENC[") {
		return false, errors.New("existing RGW credential is not SOPS encrypted")
	}
	return exists, nil
}

func verifyBootstrapBucketEncryption(ctx context.Context, o *clusterinit.InitOptions, session *bootstrap.Session, out io.Writer) error {
	if o.NoPush {
		fmt.Fprintln(out, "[finalize] bucket encryption verification deferred until the Fleet commit is pushed")
		return nil
	}
	stamp, err := session.OpenBao.GetAnnotation(ctx, "openbao", bucketEncryptionVerified)
	if err != nil || stamp != "" {
		return err
	}
	verifier, ok := session.K8s.(interface {
		VerifyBucketEncryption(context.Context, string) error
	})
	if !ok {
		return errors.New("the Kubernetes adapter cannot verify RGW encryption")
	}
	env, err := config.LoadEnv(filepath.Join(o.Repo, "clusters", o.Name, "cluster-config.env"))
	if err != nil {
		return err
	}
	host, ok := env.Get("S3_HOSTNAME")
	if !ok || host == "" {
		return errors.New("the installed S3 endpoint is missing")
	}
	fmt.Fprintln(out, "[finalize] waiting for SSE-S3, then verifying a disposable encrypted object")
	if err := verifier.VerifyBucketEncryption(ctx, "https://"+host); err != nil {
		return err
	}
	if err := session.OpenBao.SetAnnotation(ctx, "openbao", bucketEncryptionVerified, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	fmt.Fprintln(out, "[finalize] bucket SSE-S3 ready (AES256 write and read verified)")
	return nil
}
