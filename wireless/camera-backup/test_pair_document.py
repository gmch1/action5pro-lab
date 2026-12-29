from html.parser import HTMLParser
from pathlib import Path
import unittest
import zipfile

SITE=Path(__file__).parent/'cmd/camerad/site.zip'


class Assets(HTMLParser):
    def __init__(self):
        super().__init__()
        self.urls=[]

    def handle_starttag(self,tag,attrs):
        a=dict(attrs)
        if tag in ('link','script','img'):
            url=a.get('src') or a.get('href')
            if url:
                self.urls.append(url)


class SiteTests(unittest.TestCase):
    def test_local_only(self):
        with zipfile.ZipFile(SITE) as site:
            for page in ['index.html','en.html']:
                parser=Assets()
                parser.feed(site.read(page).decode())
                self.assertTrue(parser.urls)
                for url in parser.urls:
                    self.assertTrue(url.startswith('/_next/static/'),url)
                    self.assertIn(url[1:],site.namelist())
