package k8s

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/wait"
)

const bucketProbeName = "kube-dc-install-sse-s3-probe"

// VerifyBucketEncryption checks the deployed manager and verifies an encrypted
// S3 write and read using a disposable bucket in a platform namespace.
func (c *Client) VerifyBucketEncryption(ctx context.Context, endpoint string) (result error) {
	origin, err := url.Parse(endpoint)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return errors.New("bucket encryption requires a verified HTTPS S3 origin")
	}
	if err := wait.PollUntilContextTimeout(ctx, 5*time.Second, 8*time.Minute, true, c.bucketEncryptionReady); err != nil {
		return fmt.Errorf("wait for the encryption-enabled manager: %w", err)
	}
	s3HTTP, err := c.bucketEncryptionHTTP(ctx)
	if err != nil {
		return err
	}
	class, err := c.core.StorageV1().StorageClasses().Get(ctx, "ceph-bucket", metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read the probe bucket storage class: %w", err)
	}
	if class.Provisioner != "rook-ceph.ceph.rook.io/bucket" || class.ReclaimPolicy == nil || *class.ReclaimPolicy != "Delete" {
		return errors.New("the probe requires the installer-managed ceph-bucket storage class with Delete reclaim policy")
	}
	if err := ports.BeforeMutation(ctx); err != nil {
		return err
	}
	claims := c.dyn.Resource(schema.GroupVersionResource{Group: "objectbucket.io", Version: "v1alpha1", Resource: "objectbucketclaims"}).Namespace("rook-ceph")
	marker := "storage.kube-dc.com/installer-encryption-probe"
	claim, err := claims.Create(ctx, &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "objectbucket.io/v1alpha1",
		"kind":       "ObjectBucketClaim",
		"metadata": map[string]any{
			"name": bucketProbeName, "namespace": "rook-ceph", "labels": map[string]any{marker: "true"},
		},
		"spec": map[string]any{"storageClassName": "ceph-bucket", "generateBucketName": bucketProbeName},
	}}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		claim, err = claims.Get(ctx, bucketProbeName, metav1.GetOptions{})
	}
	if err != nil {
		return fmt.Errorf("prepare disposable SSE-S3 bucket: %w", err)
	}
	storageClass, _, _ := unstructured.NestedString(claim.Object, "spec", "storageClassName")
	bucketPrefix, _, _ := unstructured.NestedString(claim.Object, "spec", "generateBucketName")
	if claim.GetLabels()[marker] != "true" || storageClass != "ceph-bucket" || bucketPrefix != bucketProbeName {
		return errors.New("existing SSE-S3 probe claim is not owned by the installer")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		uid := claim.GetUID()
		if err := claims.Delete(cleanup, bucketProbeName, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil && !apierrors.IsNotFound(err) {
			result = errors.Join(result, fmt.Errorf("delete disposable SSE-S3 claim: %w", err))
		}
	}()

	var lastWriteErr error
	err = wait.PollUntilContextTimeout(ctx, 5*time.Second, 4*time.Minute, true, func(ctx context.Context) (bool, error) {
		current, err := claims.Get(ctx, bucketProbeName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if current.GetUID() != claim.GetUID() {
			return false, errors.New("SSE-S3 probe claim was replaced")
		}
		phase, _, _ := unstructured.NestedString(current.Object, "status", "phase")
		if phase != "Bound" {
			return false, nil
		}
		secret, err := c.core.CoreV1().Secrets("rook-ceph").Get(ctx, bucketProbeName, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		config, err := c.core.CoreV1().ConfigMaps("rook-ceph").Get(ctx, bucketProbeName, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !ownedByClaim(secret.OwnerReferences, current) || !ownedByClaim(config.OwnerReferences, current) {
			return false, errors.New("SSE-S3 probe credentials do not belong to the claim")
		}
		lastWriteErr = probeEncryptedObject(ctx, s3HTTP, endpoint, config.Data["BUCKET_NAME"], secret.Data["AWS_ACCESS_KEY_ID"], secret.Data["AWS_SECRET_ACCESS_KEY"])
		return lastWriteErr == nil, nil
	})
	if err != nil {
		return errors.Join(fmt.Errorf("verify encrypted object in disposable bucket: %w", err), lastWriteErr)
	}
	return nil
}

func ownedByClaim(refs []metav1.OwnerReference, claim *unstructured.Unstructured) bool {
	for _, ref := range refs {
		if ref.Kind == "ObjectBucketClaim" && ref.UID == claim.GetUID() && ref.Name == claim.GetName() {
			return true
		}
	}
	return false
}

func (c *Client) bucketEncryptionReady(ctx context.Context) (bool, error) {
	manager, err := c.core.AppsV1().Deployments("kube-dc").Get(ctx, "kube-dc-manager", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if manager.Status.ObservedGeneration < manager.Generation || manager.Status.UpdatedReplicas == 0 || manager.Status.UpdatedReplicas != manager.Status.ReadyReplicas {
		return false, nil
	}
	for _, container := range manager.Spec.Template.Spec.Containers {
		if container.Name != "manager" {
			continue
		}
		for _, env := range container.Env {
			if env.Name == "S3_BUCKET_ENCRYPTION_ENABLED" && env.Value == "true" {
				return true, nil
			}
		}
	}
	return false, nil
}

func (c *Client) bucketEncryptionHTTP(ctx context.Context) (*http.Client, error) {
	manager, err := c.core.AppsV1().Deployments("kube-dc").Get(ctx, "kube-dc-manager", metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	for _, volume := range manager.Spec.Template.Spec.Volumes {
		if volume.Name != "trusted-ca" || volume.ConfigMap == nil {
			continue
		}
		trust, err := c.core.CoreV1().ConfigMaps("kube-dc").Get(ctx, volume.ConfigMap.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, err
		}
		for _, data := range trust.Data {
			roots.AppendCertsFromPEM([]byte(data))
		}
		transport.TLSClientConfig.RootCAs = roots
		break
	}
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func probeEncryptedObject(ctx context.Context, s3HTTP *http.Client, endpoint, bucket string, access, secret []byte) error {
	if bucket == "" || len(access) == 0 || len(secret) == 0 {
		return errors.New("SSE-S3 probe bucket or credentials are incomplete")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	api := s3.New(s3.Options{
		Region: "us-east-1", BaseEndpoint: aws.String(endpoint), UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider(string(access), string(secret), ""),
		HTTPClient:  s3HTTP, Retryer: aws.NopRetryer{},
	})
	_, err := api.PutBucketEncryption(ctx, &s3.PutBucketEncryptionInput{
		Bucket: aws.String(bucket),
		ServerSideEncryptionConfiguration: &types.ServerSideEncryptionConfiguration{
			Rules: []types.ServerSideEncryptionRule{{ApplyServerSideEncryptionByDefault: &types.ServerSideEncryptionByDefault{SSEAlgorithm: types.ServerSideEncryptionAes256}}},
		},
	})
	if err != nil {
		return probeS3Error("set default encryption", err)
	}
	const key = "sse-s3-install-probe"
	payload := []byte("kube-dc SSE-S3 installation probe")
	put, err := api.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Body: bytes.NewReader(payload),
	})
	if err != nil {
		return probeS3Error("upload encrypted object", err)
	}
	if put.ServerSideEncryption != types.ServerSideEncryptionAes256 {
		return errors.New("S3 did not confirm AES256")
	}
	get, err := api.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return probeS3Error("read encrypted object", err)
	}
	defer get.Body.Close()
	body, err := io.ReadAll(io.LimitReader(get.Body, int64(len(payload)+1)))
	if err != nil || !bytes.Equal(body, payload) || get.ServerSideEncryption != types.ServerSideEncryptionAes256 {
		return errors.New("S3 did not return the AES256-encrypted probe object")
	}
	return nil
}

func probeS3Error(operation string, err error) error {
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		return fmt.Errorf("S3 %s failed (%s)", operation, apiError.ErrorCode())
	}
	return fmt.Errorf("S3 %s failed (%T)", operation, err)
}
