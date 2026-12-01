import importlib.util
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock
import zipfile

import release

spec = importlib.util.spec_from_file_location("publish_release", Path(__file__).with_name("publish-release.py"))
publisher = importlib.util.module_from_spec(spec)
spec.loader.exec_module(publisher)


class PolicyTest(unittest.TestCase):
    def test_version_grammar_and_order(self):
        tags = ['v0.9.9', 'v0.10.0-alpha.1', 'v0.10.0-beta.1', 'v0.10.0-rc.2', 'v0.10.0-rc.10', 'v0.10.0', 'v1.0.0']
        self.assertEqual(sorted(reversed(tags), key=release.version_key), tags)
        for bad in ['v01.2.3', '1.2.3', 'v1.2', 'v1.2.3-rc.0', 'v1.2.3-rc.01', 'v1.2.3+build', 'v1.2.3;echo bad', 'v1.2.3\n']:
            with self.subTest(bad=bad), self.assertRaises(ValueError): release.version_key(bad)
        release.check_next('v0.12.0', ['v0.11.0', 'v0.12.0-rc.1'])
        with self.assertRaises(ValueError): release.check_next('v0.11.1', ['v0.12.0'])

    def test_notes_must_belong_to_exact_version(self):
        content = '# Changes\n## [Unreleased]\nFuture\n## [v1.2.3] - 2026-09-27\nFixed a bug.\n## [v1.2.2]\nOld\n'
        self.assertEqual(release.release_notes('v1.2.3', content), 'Fixed a bug.\n')
        for bad in ['## [Unreleased]\nFuture', '## [v1.2.3]\n\n## [v1.2.2]\nOld', '## [v1.2.3]\nTODO']:
            with self.assertRaises(ValueError): release.release_notes('v1.2.3', bad)

    def test_real_git_tag_guards(self):
        with tempfile.TemporaryDirectory() as tmp:
            old = os.getcwd(); os.chdir(tmp)
            try:
                def git(*args): return subprocess.run(['git', *args], check=True, capture_output=True, text=True)
                git('init', '-b', 'main'); git('config', 'user.name', 'Release Test'); git('config', 'user.email', 'test@example.invalid')
                Path('CHANGELOG.md').write_text('## [v1.0.0]\nInitial release.\n')
                git('add', '.'); git('commit', '-m', 'initial'); git('update-ref', 'refs/remotes/origin/main', 'HEAD')
                git('tag', 'v1.0.0')
                with self.assertRaises(ValueError): release.validate('v1.0.0')
                git('tag', '-d', 'v1.0.0'); release.make_tag('v1.0.0', 'origin/main')
                self.assertEqual(release.validate('v1.0.0')[0], release.git('rev-parse', 'HEAD'))
                with self.assertRaises(ValueError): release.make_tag('v1.0.0', 'origin/main')
                Path('new.txt').write_text('untracked')
                with self.assertRaises(ValueError): release.validate('v1.0.0')
                git('add', '.'); git('commit', '-m', 'later')
                with self.assertRaises(ValueError): release.validate('v1.0.0')
                git('switch', '-c', 'unmerged'); Path('CHANGELOG.md').write_text('## [v1.1.0]\nA feature.\n')
                git('add', '.'); git('commit', '-m', 'feature'); git('tag', '-a', 'v1.1.0', '-m', 'feature')
                with self.assertRaises(subprocess.CalledProcessError): release.validate('v1.1.0')
            finally: os.chdir(old)

    def test_android_source_is_the_full_commit_embedding_the_core(self):
        with tempfile.TemporaryDirectory() as tmp:
            old = os.getcwd(); os.chdir(tmp)
            try:
                def git(*args): return subprocess.run(['git', *args], check=True, capture_output=True, text=True).stdout.strip()
                git('init', '-b', 'main'); git('config', 'user.name', 'Release Test'); git('config', 'user.email', 'test@example.invalid')
                Path('mobile-native').mkdir(); Path('mobile-native/app.kt').write_text('app')
                git('add', '.'); git('commit', '-m', 'app')
                first = git('rev-parse', 'HEAD')
                # APK 内嵌 Go 核心：source 身份必须是完整 commit，任何代码变更（含内核）
                # 都要让它变化，应用内更新才不会跳过。
                self.assertEqual(release.android_source(first), first)
                Path('desktop.txt').write_text('desktop only'); git('add', '.'); git('commit', '-m', 'desktop')
                desktop = git('rev-parse', 'HEAD')
                self.assertEqual(release.android_source(desktop), desktop)
                self.assertNotEqual(release.android_source(desktop), release.android_source(first))
                Path('mobile-native/app.kt').write_text('changed'); git('add', '.'); git('commit', '-m', 'mobile')
                self.assertNotEqual(release.android_source(git('rev-parse', 'HEAD')), desktop)
            finally: os.chdir(old)


class AssetsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(); self.addCleanup(self.tmp.cleanup)
        self.directory = Path(self.tmp.name)
        self.tag, self.sha = 'v1.2.3', 'a' * 40
        for name in release.required_assets(self.tag): (self.directory / name).write_text('fixture:' + name)
        self.write_android_archive_fixture()
        # The fixture SHA is not a real commit; the tree lookup is tested on its own.
        for module in (release, publisher):
            patcher = mock.patch.object(module, 'android_source', return_value='b' * 40)
            patcher.start(); self.addCleanup(patcher.stop)

    def write_android_archive_fixture(self):
        with zipfile.ZipFile(self.directory / 'easyagent-android.zip', 'w') as archive:
            archive.writestr('easyagent-android.apk', (self.directory / 'easyagent-android.apk').read_bytes())

    def test_manifest_names_the_android_source_tree(self):
        release.manifest(self.directory, self.tag, self.sha)
        self.assertEqual(json.loads((self.directory / 'release.json').read_text())['sources'], {'android': 'b' * 40})
        publisher.validate_assets(self.directory, self.tag, self.sha)
        with mock.patch.object(publisher, 'android_source', return_value='c' * 40), self.assertRaises(ValueError):
            publisher.validate_assets(self.directory, self.tag, self.sha)

    def test_exact_manifest_and_tamper_detection(self):
        release.manifest(self.directory, self.tag, self.sha)
        hashes = publisher.validate_assets(self.directory, self.tag, self.sha)
        self.assertEqual(len(hashes), len(release.required_assets(self.tag)) + 2)
        manifest = json.loads((self.directory / 'release.json').read_text())
        self.assertEqual(set(manifest['assets']), set(release.required_assets(self.tag)))
        for name, digest in manifest['assets'].items():
            self.assertEqual(digest, hashlib.sha256((self.directory / name).read_bytes()).hexdigest())
        for line in (self.directory / 'checksums.txt').read_text().splitlines():
            digest, name = line.split('  ', 1)
            self.assertEqual(digest, hashlib.sha256((self.directory / name).read_bytes()).hexdigest())
        original = (self.directory / 'checksums.txt').read_text()
        release.manifest(self.directory, self.tag, self.sha)
        self.assertEqual(original, (self.directory / 'checksums.txt').read_text())
        (self.directory / release.ASSETS[0]).write_text('corrupted')
        with self.assertRaises(ValueError): publisher.validate_assets(self.directory, self.tag, self.sha)

    def test_missing_and_unexpected_assets_fail_closed(self):
        (self.directory / 'easyagent-linux-amd64').unlink()
        with self.assertRaises(ValueError): release.manifest(self.directory, self.tag, self.sha)
        (self.directory / 'easyagent-linux-amd64').write_text('ok')
        (self.directory / 'old-binary').write_text('leftover')
        with self.assertRaises(ValueError): release.manifest(self.directory, self.tag, self.sha)

    def test_desktop_assets_required_from_first_desktop_version(self):
        self.assertEqual(len(release.ASSETS), 10)
        self.assertEqual(release.required_assets('v0.1.0'), release.ASSETS)
        for tag in ('v0.2.0-alpha.1', 'v0.2.0-beta.1', 'v0.2.0-rc.1', 'v0.2.0'):
            with self.subTest(tag=tag):
                # Apple Silicon only; the Intel DMG was dropped from v0.11.0.
                self.assertEqual(release.required_assets(tag), release.ASSETS + (
                    f'EasyAgent-{tag[1:]}-arm64.dmg',))

    def test_native_asset_required_from_promotion_version(self):
        self.assertEqual(release.native_assets('v0.15.11'), ())
        self.assertEqual(release.native_assets('v0.15.12'), ('easyagent-native-darwin-arm64.dmg',))
        self.assertEqual(
            release.required_assets('v1.2.3'),
            release.ASSETS + release.native_assets(self.tag) + release.android_assets(self.tag) + release.mygo_android_assets('v1.2.3') + release.server_assets(self.tag),
        )

    def test_linux_native_and_server_assets_start_at_v0_21_0(self):
        v20 = release.required_assets('v0.20.0')
        for name in ('easyagent-native-linux-amd64.deb', 'easyagent-0.20.0-linux-amd64.tar.gz',
                     'update-linux-arm64.json', 'easyagent-server_0.20.0-1_amd64.deb'):
            self.assertNotIn(name, v20)
        for tag in ('v0.21.0-alpha.1', 'v0.21.0-rc.1', 'v0.21.0'):
            with self.subTest(tag=tag):
                assets = release.required_assets(tag)
                for arch in ('amd64', 'arm64'):
                    self.assertIn(f'easyagent-native-linux-{arch}.deb', assets)
                    self.assertIn(f'easyagent-native-install-linux-{arch}.sh', assets)
                    self.assertIn(f'easyagent-{tag[1:]}-linux-{arch}.tar.gz', assets)
                    self.assertIn(f'update-linux-{arch}.json', assets)
                    self.assertIn(f'easyagent-server_{tag[1:]}-1_{arch}.deb', assets)
                # The server debs ride with the core build's partial manifest.
        self.assertEqual(release.server_assets('v0.20.0'), ())
        self.assertEqual(len(release.server_assets('v0.21.0')), 2)

    def test_windows_core_and_native_assets_start_at_v0_39_4(self):
        # The core binaries join ASSETS unconditionally (cross-compiled for
        # every release); only the native installer has a version gate. The
        # Windows executables carry the .exe suffix in the release manifest.
        self.assertIn('easyagent-windows-amd64.exe', release.required_assets('v0.1.0'))
        self.assertIn('easyagent-bridge-windows-amd64.exe', release.required_assets('v0.1.0'))
        self.assertNotIn('easyagent-native-windows-amd64-setup.exe', release.required_assets('v0.39.3'))
        for tag in ('v0.39.4-alpha.1', 'v0.39.4-beta.1', 'v0.39.4-rc.1', 'v0.39.4'):
            with self.subTest(tag=tag):
                assets = release.required_assets(tag)
                self.assertIn('easyagent-windows-amd64.exe', assets)
                self.assertIn('easyagent-bridge-windows-amd64.exe', assets)
                self.assertIn('easyagent-native-windows-amd64-setup.exe', assets)
        # The Windows installer is the only native asset without a signed
        # update manifest: it must not invent update-windows-amd64.json.
        self.assertNotIn('update-windows-amd64.json', release.required_assets('v0.39.4'))

    def test_electron_retirement_preserves_historical_manifests(self):
        self.assertEqual(release.desktop_assets('v0.15.12'), ('EasyAgent-0.15.12-arm64.dmg',))
        for tag in ('v0.16.0-alpha.1', 'v0.16.0', 'v1.0.0'):
            self.assertEqual(release.desktop_assets(tag), ())
            self.assertEqual(release.required_assets(tag), release.ASSETS + release.native_assets(tag) + release.android_assets(tag) + release.mygo_android_assets(tag) + release.server_assets(tag))

    def test_each_missing_client_asset_rejects_manifest_and_publish(self):
        release.manifest(self.directory, self.tag, self.sha)
        for name in release.native_assets(self.tag) + release.android_assets(self.tag) + release.server_assets(self.tag):
            path = self.directory / name
            content = path.read_bytes()
            path.unlink()
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'missing or empty'):
                release.manifest(self.directory, self.tag, self.sha)
            with mock.patch.object(publisher, 'api') as api, self.assertRaises(ValueError):
                publisher.publish(self.tag, self.sha, self.directory)
            api.assert_not_called()
            path.write_bytes(content)

    def test_wrong_version_and_extra_desktop_assets_rejected(self):
        release.manifest(self.directory, self.tag, self.sha)
        correct = self.directory / release.native_assets(self.tag)[0]
        wrong = self.directory / 'EasyAgent-0.2.0-rc.1-arm64.dmg'
        correct.rename(wrong)
        with self.assertRaisesRegex(ValueError, 'unexpected'):
            release.manifest(self.directory, self.tag, self.sha)
        with self.assertRaises(ValueError): publisher.validate_assets(self.directory, self.tag, self.sha)
        wrong.rename(correct)
        wrong.write_text('unexpected desktop build')
        with self.assertRaisesRegex(ValueError, 'unexpected'):
            release.manifest(self.directory, self.tag, self.sha)
        with self.assertRaises(ValueError): publisher.validate_assets(self.directory, self.tag, self.sha)

    def test_core_only_manifest_is_never_publishable(self):
        # Server debs join the partial core-only manifest from v0.21.0; older
        # tags must not see them, so each iteration stages only its own set.
        client = release.desktop_assets(self.tag) + release.native_assets(self.tag) + release.android_assets(self.tag) + release.mygo_android_assets(self.tag)
        for name in client: (self.directory / name).unlink()
        for tag in (self.tag, 'v0.1.0'):
            with self.subTest(tag=tag):
                required = set(release.ASSETS + release.server_assets(tag))
                for name in release.server_assets(self.tag):
                    path = self.directory / name
                    if name in required and not path.exists(): path.write_text('fixture:' + name)
                    if name not in required: path.unlink(missing_ok=True)
                release.manifest(self.directory, tag, self.sha, core_only=True)
                manifest = json.loads((self.directory / 'release.json').read_text())
                self.assertTrue(manifest['core_only'])
                self.assertEqual(set(manifest['assets']), required)
                with mock.patch.object(publisher, 'api') as api, self.assertRaises(ValueError):
                    publisher.publish(tag, self.sha, self.directory)
                api.assert_not_called()
        for name in release.server_assets(self.tag):
            path = self.directory / name
            if not path.exists(): path.write_text('fixture:' + name)
        for name in client: (self.directory / name).write_text('fixture:' + name)
        self.write_android_archive_fixture()
        release.manifest(self.directory, self.tag, self.sha)
        manifest = json.loads((self.directory / 'release.json').read_text())
        manifest['core_only'] = True
        (self.directory / 'release.json').write_text(json.dumps(manifest))
        with mock.patch.object(publisher, 'api') as api, self.assertRaisesRegex(ValueError, 'partial core-only'):
            publisher.publish(self.tag, self.sha, self.directory)
        api.assert_not_called()

    def test_mismatched_android_archive_cannot_be_published_with_matching_outer_hashes(self):
        release.manifest(self.directory, self.tag, self.sha)
        with zipfile.ZipFile(self.directory / 'easyagent-android.zip', 'w') as archive:
            archive.writestr('easyagent-android.apk', b'wrong signed APK')
        with self.assertRaisesRegex(ValueError, 'identical signed APK'):
            release.manifest(self.directory, self.tag, self.sha)
        manifest = json.loads((self.directory / 'release.json').read_text())
        manifest['assets']['easyagent-android.zip'] = hashlib.sha256((self.directory / 'easyagent-android.zip').read_bytes()).hexdigest()
        (self.directory / 'release.json').write_text(json.dumps(manifest))
        names = set(release.required_assets(self.tag)) | {'release.json'}
        (self.directory / 'checksums.txt').write_text(''.join(
            f'{hashlib.sha256((self.directory / name).read_bytes()).hexdigest()}  {name}\n' for name in sorted(names)))
        with mock.patch.object(publisher, 'api') as api, self.assertRaisesRegex(ValueError, 'identical signed APK'):
            publisher.publish(self.tag, self.sha, self.directory)
        api.assert_not_called()

    def test_manifest_cli_requires_explicit_core_only(self):
        for name in release.desktop_assets(self.tag) + release.native_assets(self.tag) + release.android_assets(self.tag) + release.mygo_android_assets(self.tag): (self.directory / name).unlink()
        command = ['python3', str(Path(release.__file__)), 'manifest', self.tag, self.sha, str(self.directory)]
        result = subprocess.run(command, capture_output=True, text=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('missing or empty release asset', result.stderr)
        result = subprocess.run(command + ['--core-only'], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(json.loads((self.directory / 'release.json').read_text())['core_only'])

    def test_old_release_manifest_remains_compatible(self):
        for name in release.desktop_assets(self.tag) + release.native_assets(self.tag) + release.android_assets(self.tag) + release.mygo_android_assets(self.tag) + release.server_assets(self.tag): (self.directory / name).unlink()
        tag = 'v0.1.0'
        release.manifest(self.directory, tag, self.sha)
        data = json.loads((self.directory / 'release.json').read_text())
        self.assertEqual(set(data), {'version', 'commit', 'assets'})
        hashes = publisher.validate_assets(self.directory, tag, self.sha)
        self.assertEqual(set(hashes), set(release.ASSETS) | {'release.json', 'checksums.txt'})

    def test_existing_release_is_never_uploaded_or_modified(self):
        release.manifest(self.directory, self.tag, self.sha)
        with mock.patch.object(publisher, 'api', side_effect=[{'sha': self.sha}, {'draft': False}]) as api, \
             mock.patch.object(publisher, 'release_notes', return_value='notes'), \
             mock.patch.object(publisher.subprocess, 'run') as run:
            # The real root changelog exists; notes are supplied independently for this test.
            with self.assertRaisesRegex(ValueError, 'already published'): publisher.publish(self.tag, self.sha, self.directory)
            self.assertEqual(api.call_count, 2); run.assert_not_called()

    def test_upload_failure_leaves_draft_unpublished(self):
        release.manifest(self.directory, self.tag, self.sha)
        with mock.patch.object(publisher, 'api', side_effect=[{'sha': self.sha}, None, {'id': 1}]) as api, \
             mock.patch.object(publisher, 'release_notes', return_value='notes'), \
             mock.patch.object(publisher.subprocess, 'run', side_effect=subprocess.CalledProcessError(1, 'upload')):
            with self.assertRaises(subprocess.CalledProcessError): publisher.publish(self.tag, self.sha, self.directory)
            self.assertFalse(any(call.args[0] == 'PATCH' for call in api.call_args_list))

    def test_only_verified_uploads_are_published(self):
        release.manifest(self.directory, self.tag, self.sha)
        hashes = publisher.validate_assets(self.directory, self.tag, self.sha)
        assets = [{'name': n, 'state': 'uploaded', 'digest': 'sha256:' + h} for n, h in hashes.items()]
        for corrupt in (True, False):
            uploaded = json.loads(json.dumps(assets))
            if corrupt: uploaded[0]['digest'] = 'sha256:' + '0' * 64
            responses = [{'sha': self.sha}, None, {'id': 1}, {'draft': True, 'assets': uploaded}, {'sha': self.sha}, {}]
            with mock.patch.object(publisher, 'api', side_effect=responses) as api, \
                 mock.patch.object(publisher, 'release_notes', return_value='notes'), mock.patch.object(publisher.subprocess, 'run'):
                if corrupt:
                    with self.assertRaisesRegex(ValueError, 'integrity'): publisher.publish(self.tag, self.sha, self.directory)
                    self.assertFalse(any(call.args[0] == 'PATCH' for call in api.call_args_list))
                else:
                    publisher.publish(self.tag, self.sha, self.directory)
                    self.assertEqual(api.call_args.args[0], 'PATCH')
                    self.assertFalse(api.call_args.args[2]['draft'])


if __name__ == '__main__': unittest.main()
