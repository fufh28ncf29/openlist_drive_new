import os
from pathlib import Path
import plistlib
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import export
import sign_android


class Validation(unittest.TestCase):
    def test_ipa(self):
        plist = dict(CFBundleIdentifier=export.CONFIG["identifier"],
                     CFBundleExecutable="Drive",
                     NSAppTransportSecurity=dict(NSAllowsLocalNetworking=True))
        with patch.object(export, "ZipFile") as archive:
            package = archive.return_value.__enter__.return_value
            package.namelist.return_value = ["Payload/Drive.app/Info.plist",
                                             "Payload/Drive.app/Frameworks/F.framework/Info.plist"]
            package.read.side_effect = lambda _: plistlib.dumps(plist)
            package.getinfo.return_value.file_size = 2**24
            package.testzip.return_value = None
            export.validate_ipa("fixture")
            package.getinfo.assert_called_with("Payload/Drive.app/Drive")
            package.testzip.return_value = "corrupt"
            with self.assertRaisesRegex(ValueError,"invalid IPA"):
                export.validate_ipa("fixture")
            package.testzip.return_value = None
            del plist["NSAppTransportSecurity"]
            with self.assertRaisesRegex(ValueError,"networking"):
                export.validate_ipa("fixture")
            plist["CFBundleIdentifier"] = "wrong"
            with self.assertRaisesRegex(ValueError,"bundle"):
                export.validate_ipa("fixture")

    def test_signing_requires_explicit_consent(self):
        with patch.dict(os.environ,{},clear=True):
            with self.assertRaisesRegex(RuntimeError,"opt-in"):
                sign_android.main()
            os.environ.update(TEMPORARY_KEY="true",ANDROID_KEY_ALIAS="partial")
            with self.assertRaisesRegex(RuntimeError,"Incomplete"):
                sign_android.main()

    def test_version_code_bounds(self):
        with patch.dict(os.environ,GITHUB_RUN_NUMBER="37"):
            self.assertEqual(export.build_number(),37)
            for value in ("0","-1","100000000","development"):
                os.environ["GITHUB_RUN_NUMBER"] = value
                with self.assertRaises(ValueError):
                    export.build_number()

    def test_android_page_compatibility(self):
        with patch.object(export.subprocess,"check_output") as probe:
            probe.return_value = "Machine: AArch64\n  LOAD x R 0x4000\n  LOAD x RW 0x10000"
            export.validate_android_lib(Path("library.so"))
            for broken in ("Machine: ARM\n LOAD x R 0x4000","AArch64","AArch64\n LOAD x R 0x4000\n LOAD x RW 0x1000"):
                probe.return_value = broken
                with self.assertRaises(ValueError):
                    export.validate_android_lib(Path("library.so"))

    def test_checksums_and_duplicate_rejection(self):
        with TemporaryDirectory() as tmp, patch.object(export,"OUT",Path(tmp)), patch.dict(os.environ,GITHUB_SHA="abc"):
            with self.assertRaises(ValueError):
                export.checksums()
            (export.OUT/"test.exe").write_bytes(b"abc")
            export.checksums()
            self.assertEqual((export.OUT/"SOURCE.txt").read_text(),"abc\n")
            self.assertEqual((export.OUT/"SHA256SUMS.txt").read_text(),
                "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  test.exe\n")
            (export.OUT/"second.exe").touch()
            with self.assertRaises(ValueError):
                export.checksums()
